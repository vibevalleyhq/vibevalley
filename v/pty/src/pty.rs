//! PTY plumbing: spawning, the reader/writer/waiter threads, and the few
//! process queries the session needs.

use std::os::fd::{AsRawFd, FromRawFd, OwnedFd, RawFd};
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, mpsc};

use crate::command::CommandBuilder;
use crate::hooks::{HookRuntime, ResolvedTerminalHooks};
use crate::{PtyError, PtySize, PtySpawnOptions, Result};

/// Events emitted by the PTY reader and child-waiter threads.
#[derive(Debug)]
pub enum PtyEvent {
    Data(Vec<u8>),
    Eof,
    ChildExited(Option<i32>),
}

const READ_CHUNK: usize = 64 * 1024;
/// Bytes the reader may have queued for the session thread before it waits.
const MAX_OUTSTANDING: usize = 512 * 1024;

fn winsize(size: PtySize) -> libc::winsize {
    libc::winsize {
        ws_row: size.rows.max(1),
        ws_col: size.cols.max(1),
        ws_xpixel: size.cols.saturating_mul(size.cell_width_px),
        ws_ypixel: size.rows.saturating_mul(size.cell_height_px),
    }
}

/// A new PTY pair at `size`, both ends close-on-exec (the child gets the slave as its stdio, not by inheritance).
fn open_pty(size: PtySize) -> std::io::Result<(OwnedFd, OwnedFd)> {
    // macOS openpty finds the slave through ptsname, which returns a static buffer: two threads opening PTYs at
    // once can read each other's name and fail (errno -6). One at a time.
    static OPENPTY: Mutex<()> = Mutex::new(());
    let (mut master, mut slave): (RawFd, RawFd) = (-1, -1);
    let mut ws = winsize(size);
    {
        let _one = OPENPTY.lock().unwrap_or_else(|p| p.into_inner());
        if unsafe { libc::openpty(&mut master, &mut slave, std::ptr::null_mut(), std::ptr::null_mut(), &mut ws) } != 0 {
            return Err(std::io::Error::last_os_error());
        }
    }
    let (master, slave) = unsafe { (OwnedFd::from_raw_fd(master), OwnedFd::from_raw_fd(slave)) };
    for fd in [&master, &slave] {
        unsafe { libc::fcntl(fd.as_raw_fd(), libc::F_SETFD, libc::FD_CLOEXEC) };
    }
    Ok((master, slave))
}

/// Backpressure between the reader thread and the session thread, so a flood
/// of output cannot queue without bound.
pub struct Budget {
    outstanding: AtomicUsize,
    closed: AtomicBool,
    waiter: Mutex<Option<std::thread::Thread>>,
}

impl Budget {
    fn new() -> Self {
        Self {
            outstanding: AtomicUsize::new(0),
            closed: AtomicBool::new(false),
            waiter: Mutex::new(None),
        }
    }

    /// Returns false once the budget is closed.
    fn acquire(&self, n: usize) -> bool {
        loop {
            if self.closed.load(Ordering::Acquire) {
                return false;
            }
            if self.outstanding.load(Ordering::Acquire) < MAX_OUTSTANDING {
                self.outstanding.fetch_add(n, Ordering::AcqRel);
                return !self.closed.load(Ordering::Acquire);
            }
            let mut waiter = self.waiter.lock().unwrap_or_else(|e| e.into_inner());
            if self.closed.load(Ordering::Acquire) || self.outstanding.load(Ordering::Acquire) < MAX_OUTSTANDING {
                continue;
            }
            *waiter = Some(std::thread::current());
            drop(waiter);
            std::thread::park();
        }
    }

    pub fn release(&self, n: usize) {
        let _ = self
            .outstanding
            .try_update(Ordering::AcqRel, Ordering::Acquire, |cur| Some(cur.saturating_sub(n)));
        if let Some(thread) = self.waiter.lock().unwrap_or_else(|e| e.into_inner()).take() {
            thread.unpark();
        }
    }

    fn close(&self) {
        self.closed.store(true, Ordering::Release);
        if let Some(thread) = self.waiter.lock().unwrap_or_else(|e| e.into_inner()).take() {
            thread.unpark();
        }
    }
}

pub struct Pty {
    pub master: OwnedFd,
    /// Kept open until the child exits: macOS discards output still buffered
    /// in the PTY when the last slave descriptor closes.
    pub slave: Option<OwnedFd>,
    pub pid: Option<i32>,
    pub budget: Arc<Budget>,
    pub writer: mpsc::Sender<Vec<u8>>,
    /// Closing this end stops the reader and writer threads.
    wake: Option<OwnedFd>,
    /// Isolated per-tab temp shims / ZDOTDIR wrapper, removed on shutdown or drop.
    hook_runtime: Option<HookRuntime>,
}

impl Pty {
    pub fn write(&self, bytes: Vec<u8>) {
        if !bytes.is_empty() {
            let _ = self.writer.send(bytes);
        }
    }

    pub fn resize(&self, size: PtySize) {
        let ws = winsize(size);
        unsafe { libc::ioctl(self.master.as_raw_fd(), libc::TIOCSWINSZ, &ws) };
    }

    pub fn foreground_pgid(&self) -> Option<i32> {
        foreground_pgid(self.master.as_raw_fd())
    }

    pub fn release_slave(&mut self) {
        self.slave = None;
    }

    pub fn shutdown(&mut self) {
        self.budget.close();
        self.wake = None;
        self.slave = None;
        self.hook_runtime = None;
    }
}

impl Drop for Pty {
    fn drop(&mut self) {
        self.shutdown();
    }
}

fn dup(fd: RawFd) -> std::io::Result<OwnedFd> {
    let new = unsafe { libc::fcntl(fd, libc::F_DUPFD_CLOEXEC, 0) };
    if new < 0 {
        return Err(std::io::Error::last_os_error());
    }
    Ok(unsafe { OwnedFd::from_raw_fd(new) })
}

fn pipe() -> std::io::Result<(OwnedFd, OwnedFd)> {
    let mut fds = [0; 2];
    if unsafe { libc::pipe(fds.as_mut_ptr()) } != 0 {
        return Err(std::io::Error::last_os_error());
    }
    for fd in fds {
        unsafe { libc::fcntl(fd, libc::F_SETFD, libc::FD_CLOEXEC) };
    }
    Ok(unsafe { (OwnedFd::from_raw_fd(fds[0]), OwnedFd::from_raw_fd(fds[1])) })
}

fn spawn_err(e: impl std::fmt::Display) -> PtyError {
    PtyError::Spawn(e.to_string())
}

fn command(opts: &PtySpawnOptions, hooks: &ResolvedTerminalHooks) -> Result<(CommandBuilder, Option<HookRuntime>)> {
    let mut cmd = match &opts.program {
        Some(program) => {
            let mut cmd = CommandBuilder::new(program);
            cmd.args(&opts.args);
            cmd
        }
        None if opts.args.is_empty() => CommandBuilder::new_default_prog(),
        None => {
            let shell = CommandBuilder::new_default_prog().get_shell();
            let mut cmd = CommandBuilder::new(shell);
            cmd.args(&opts.args);
            cmd
        }
    };
    cmd.cwd(&opts.cwd);
    cmd.env("TERM", "xterm-256color");
    cmd.env("COLORTERM", "truecolor");
    cmd.env("TERM_PROGRAM", "VibeValley");
    let history_active = crate::history::apply_pty_env(&mut cmd, &opts.env);
    let hook_runtime = crate::hooks::apply_pty_hooks(&mut cmd, &opts.env, hooks, history_active).map_err(spawn_err)?;
    Ok((cmd, hook_runtime))
}

/// Opens the PTY, starts the child and the three helper threads. Returns the
/// PTY plus a duplicate of the master descriptor for the session handle.
pub fn spawn<F>(opts: &PtySpawnOptions, hooks: &ResolvedTerminalHooks, on_event: F) -> Result<(Pty, OwnedFd)>
where
    F: Fn(PtyEvent) -> bool + Send + Sync + 'static,
{
    let on_event: Arc<dyn Fn(PtyEvent) -> bool + Send + Sync> = Arc::new(on_event);
    let (master, slave) = open_pty(opts.size).map_err(spawn_err)?;
    let (cmd, hook_runtime) = command(opts, hooks)?;
    let mut child = cmd.spawn_on(&slave).map_err(spawn_err)?;
    let pid = i32::try_from(child.id()).ok();

    let master_fd = master.as_raw_fd();
    // O_NONBLOCK lives on the shared open file description, so one call
    // covers the reader and writer duplicates too.
    unsafe {
        let flags = libc::fcntl(master_fd, libc::F_GETFL);
        libc::fcntl(master_fd, libc::F_SETFL, flags | libc::O_NONBLOCK);
    }
    let read_fd = dup(master_fd).map_err(spawn_err)?;
    let write_fd = dup(master_fd).map_err(spawn_err)?;
    let handle_fd = dup(master_fd).map_err(spawn_err)?;
    let (wake_r, wake_w) = pipe().map_err(spawn_err)?;
    let wake_r2 = dup(wake_r.as_raw_fd()).map_err(spawn_err)?;

    let budget = Arc::new(Budget::new());
    let (writer_tx, writer_rx) = mpsc::channel::<Vec<u8>>();

    let thread = |name: &str| std::thread::Builder::new().name(name.to_string());

    {
        let on_event = Arc::clone(&on_event);
        let budget = budget.clone();
        thread("v-pty-read")
            .spawn(move || read_loop(read_fd, wake_r, &budget, &*on_event))
            .map_err(spawn_err)?;
    }
    thread("v-pty-write")
        .spawn(move || write_loop(write_fd, wake_r2, &writer_rx))
        .map_err(spawn_err)?;
    thread("v-pty-wait")
        .spawn(move || {
            // A child ended by a signal has no exit code.
            let code = child.wait().ok().and_then(|status| status.code());
            let _ = on_event(PtyEvent::ChildExited(code));
        })
        .map_err(spawn_err)?;

    Ok((
        Pty {
            master,
            slave: Some(slave),
            pid,
            budget,
            writer: writer_tx,
            wake: Some(wake_w),
            hook_runtime,
        },
        handle_fd,
    ))
}

/// Waits until `fd` is ready for `events`. Returns false when the wake pipe
/// fired (shutdown) or polling failed.
fn wait_ready(fd: RawFd, events: libc::c_short, wake: RawFd) -> bool {
    loop {
        let mut fds = [
            libc::pollfd { fd, events, revents: 0 },
            libc::pollfd {
                fd: wake,
                events: libc::POLLIN,
                revents: 0,
            },
        ];
        let n = unsafe { libc::poll(fds.as_mut_ptr(), 2, -1) };
        if n < 0 {
            if std::io::Error::last_os_error().kind() == std::io::ErrorKind::Interrupted {
                continue;
            }
            return false;
        }
        if fds[1].revents != 0 {
            return false;
        }
        if fds[0].revents != 0 {
            return true;
        }
    }
}

fn read_loop(fd: OwnedFd, wake: OwnedFd, budget: &Budget, on_event: &(dyn Fn(PtyEvent) -> bool + Send + Sync)) {
    let mut buf = vec![0u8; READ_CHUNK];
    loop {
        if !wait_ready(fd.as_raw_fd(), libc::POLLIN, wake.as_raw_fd()) {
            return;
        }
        let n = unsafe { libc::read(fd.as_raw_fd(), buf.as_mut_ptr().cast(), buf.len()) };
        if n > 0 {
            let n = n as usize;
            if !budget.acquire(n) || !on_event(PtyEvent::Data(buf[..n].to_vec())) {
                return;
            }
            continue;
        }
        if n < 0 {
            match std::io::Error::last_os_error().kind() {
                std::io::ErrorKind::WouldBlock | std::io::ErrorKind::Interrupted => continue,
                _ => {}
            }
        }
        // 0 or EIO: every slave descriptor is closed.
        let _ = on_event(PtyEvent::Eof);
        return;
    }
}

fn write_loop(fd: OwnedFd, wake: OwnedFd, rx: &mpsc::Receiver<Vec<u8>>) {
    while let Ok(bytes) = rx.recv() {
        let mut rest = &bytes[..];
        while !rest.is_empty() {
            let n = unsafe { libc::write(fd.as_raw_fd(), rest.as_ptr().cast(), rest.len()) };
            if n >= 0 {
                rest = &rest[n as usize..];
                continue;
            }
            match std::io::Error::last_os_error().kind() {
                std::io::ErrorKind::Interrupted => {}
                std::io::ErrorKind::WouldBlock => {
                    if !wait_ready(fd.as_raw_fd(), libc::POLLOUT, wake.as_raw_fd()) {
                        return;
                    }
                }
                _ => return,
            }
        }
    }
}

pub fn foreground_pgid(fd: RawFd) -> Option<i32> {
    match unsafe { libc::tcgetpgrp(fd) } {
        pgid if pgid > 0 => Some(pgid),
        _ => None,
    }
}

/// A negative `pid` signals that process group. 0 and -1 are refused: they
/// would hit our own group or every process we may signal.
pub fn signal(pid: i32, signal: libc::c_int) {
    if pid != 0 && pid != -1 {
        unsafe { libc::kill(pid, signal) };
    }
}

#[cfg(target_os = "macos")]
pub fn process_cwd(pid: i32) -> Option<PathBuf> {
    use std::os::unix::ffi::OsStrExt;

    let mut info = std::mem::MaybeUninit::<libc::proc_vnodepathinfo>::zeroed();
    let size = std::mem::size_of::<libc::proc_vnodepathinfo>() as libc::c_int;
    let written = unsafe { libc::proc_pidinfo(pid, libc::PROC_PIDVNODEPATHINFO, 0, info.as_mut_ptr().cast(), size) };
    if written < size {
        return None;
    }
    let info = unsafe { info.assume_init() };
    let path = unsafe { std::ffi::CStr::from_ptr(info.pvi_cdir.vip_path.as_ptr().cast()) };
    let bytes = path.to_bytes();
    (!bytes.is_empty()).then(|| PathBuf::from(std::ffi::OsStr::from_bytes(bytes)))
}

#[cfg(not(target_os = "macos"))]
pub fn process_cwd(pid: i32) -> Option<PathBuf> {
    std::fs::read_link(format!("/proc/{pid}/cwd")).ok()
}
