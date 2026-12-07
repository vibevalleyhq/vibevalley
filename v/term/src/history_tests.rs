use std::path::Path;
use std::time::{Duration, Instant};

use crate::history::{configure_env, history_dir_for, history_file_for, shim_dir_for};
use crate::{Key, KeyInput, Mods, Rgb, SpawnOptions, TermEvent, TermSession, TermSize, Theme};

fn test_theme() -> Theme {
    Theme {
        foreground: Rgb(220, 220, 220),
        background: Rgb(20, 20, 20),
        cursor: Rgb(255, 255, 255),
        selection: Rgb(60, 80, 120),
        ansi: [Rgb(0, 0, 0); 16],
    }
}

fn screen_text(session: &TermSession) -> String {
    let snap = session.snapshot();
    snap.rows
        .iter()
        .map(|row| {
            let mut line = String::new();
            let mut col = 0;
            for run in &row.runs {
                while col < run.start_col {
                    line.push(' ');
                    col += 1;
                }
                line.push_str(&run.text);
                col += run.cols;
            }
            line
        })
        .collect::<Vec<_>>()
        .join("\n")
}

fn wait_for_text(session: &TermSession, events: &std::sync::mpsc::Receiver<TermEvent>, needle: &str) {
    let deadline = Instant::now() + Duration::from_secs(10);
    loop {
        let text = screen_text(session);
        if text.contains(needle) {
            return;
        }
        let remaining = deadline.saturating_duration_since(Instant::now());
        if remaining.is_zero() || events.recv_timeout(remaining).is_err() {
            panic!("timed out waiting for {needle:?}; screen:\n{}", screen_text(session));
        }
    }
}

#[test]
fn zsh_shim_forwards_user_rcs_persists_per_tab_history_and_reloads_on_restart() {
    let dir = tempfile::tempdir().unwrap();
    let user_home = dir.path().join("home");
    let user_zdotdir = dir.path().join("user_zdot");
    let data_dir = dir.path().join("data");
    std::fs::create_dir_all(&user_home).unwrap();
    std::fs::create_dir_all(&user_zdotdir).unwrap();

    let global_hist = user_home.join(".zsh_history");
    std::fs::write(&global_hist, ": 1000:0;echo global_hist_entry\n").unwrap();

    std::fs::write(user_zdotdir.join(".zshenv"), "export USER_ZSHENV=yes\n").unwrap();
    std::fs::write(user_zdotdir.join(".zprofile"), "export USER_ZPROFILE=yes\n").unwrap();
    let orig_zshrc = format!(
        "setopt NO_UNSET\nexport USER_ZSHRC_ZDOTDIR=\"$ZDOTDIR\"\nHISTFILE=\"{}\"\nHISTSIZE=5000\nSAVEHIST=5000\nPS1=\"VVTEST> \"\n",
        global_hist.display()
    );
    std::fs::write(user_zdotdir.join(".zshrc"), &orig_zshrc).unwrap();

    let shim_dir = shim_dir_for(&data_dir);
    let hist_dir = history_dir_for(&data_dir);
    let tab1_hist = history_file_for(&hist_dir, "tab1");
    let tab2_hist = history_file_for(&hist_dir, "tab2");

    let make_opts = |hist_file: &Path| {
        let mut env = vec![
            ("HOME".into(), user_home.to_string_lossy().into_owned()),
            ("ZDOTDIR".into(), user_zdotdir.to_string_lossy().into_owned()),
        ];
        configure_env(&mut env, &shim_dir, hist_file);
        SpawnOptions {
            cwd: dir.path().to_path_buf(),
            program: Some("/bin/zsh".into()),
            args: vec!["-l".into()],
            env,
            size: TermSize {
                cols: 120,
                rows: 24,
                cell_width_px: 8,
                cell_height_px: 16,
            },
            scrollback_lines: 500,
            theme: test_theme(),
        }
    };

    let (tx1, rx1) = std::sync::mpsc::channel();
    let s1 = TermSession::spawn(make_opts(&tab1_hist), move |ev| {
        let _ = tx1.send(ev);
    })
    .unwrap();
    wait_for_text(&s1, &rx1, "VVTEST>");
    s1.send_text("echo CHECK:$USER_ZSHENV:$USER_ZPROFILE:$USER_ZSHRC_ZDOTDIR\n");
    wait_for_text(&s1, &rx1, &format!("CHECK:yes:yes:{}", user_zdotdir.display()));
    s1.send_text("echo tab1_unique_command\n");
    wait_for_text(&s1, &rx1, "tab1_unique_command");
    s1.shutdown_and_wait(Duration::from_secs(3));
    assert!(!s1.is_alive());

    let (tx2, rx2) = std::sync::mpsc::channel();
    let s2 = TermSession::spawn(make_opts(&tab2_hist), move |ev| {
        let _ = tx2.send(ev);
    })
    .unwrap();
    wait_for_text(&s2, &rx2, "VVTEST>");
    s2.send_text("echo tab2_later_command\n");
    wait_for_text(&s2, &rx2, "tab2_later_command");
    s2.shutdown_and_wait(Duration::from_secs(3));
    assert!(!s2.is_alive());

    assert_eq!(std::fs::read_to_string(user_zdotdir.join(".zshrc")).unwrap(), orig_zshrc);
    assert!(tab1_hist.exists());
    assert!(tab2_hist.exists());

    let (tx, rx) = std::sync::mpsc::channel();
    let s1_restored = TermSession::spawn(make_opts(&tab1_hist), move |ev| {
        let _ = tx.send(ev);
    })
    .unwrap();
    wait_for_text(&s1_restored, &rx, "VVTEST>");
    s1_restored.send_key(KeyInput {
        key: Key::Up,
        mods: Mods::default(),
        text: None,
    });
    wait_for_text(&s1_restored, &rx, "VVTEST> echo tab1_unique_command");
    s1_restored.send_text("\n");
    wait_for_text(&s1_restored, &rx, "tab1_unique_command");
    s1_restored.send_text("fc -l 1 | grep -q global_hist_entry && echo GLOBAL_OK\n");
    wait_for_text(&s1_restored, &rx, "GLOBAL_OK");
    s1_restored.send_text("exit\n");
    let deadline = Instant::now() + Duration::from_secs(5);
    while let Ok(ev) = rx.recv_timeout(deadline.saturating_duration_since(Instant::now())) {
        if matches!(ev, TermEvent::Exited { .. }) {
            break;
        }
    }
    assert!(!s1_restored.is_alive());
}
