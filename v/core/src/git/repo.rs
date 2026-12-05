use std::collections::BTreeSet;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

use crate::git::cmd::{Cmd, block_on, failure, nul_list, path_bytes, path_from_bytes, split_nul};
use crate::git::diff::{self, ParsedFile};
use crate::git::read;
use crate::git::{
    Branch, Change, Commit, DiffTarget, FileDiff, GitError, Hunk, LineChanges, LineKind, MergeCheck, Repo, Result, Snapshot, Status, Worktree, status,
};

const SNAPSHOT_REFS: &str = "refs/vibevalley/snapshots";
const PATHSPEC_STDIN: [&str; 2] = ["--pathspec-from-file=-", "--pathspec-file-nul"];

/// A private index file inside the git dir, so plumbing can stage things
/// without the user's index noticing. Removed on drop.
struct TempIndex {
    path: PathBuf,
}

impl Drop for TempIndex {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.path);
        let mut lock = self.path.clone().into_os_string();
        lock.push(".lock");
        let _ = std::fs::remove_file(lock);
    }
}

/// Revisions and branch names are passed as plain arguments; one that starts
/// with `-` would be read as an option.
pub(crate) fn check_rev(command: &str, rev: &str) -> Result<()> {
    if rev.is_empty() || rev.starts_with('-') || rev.contains('\0') {
        return Err(GitError::Command {
            command: command.to_string(),
            stderr: format!("invalid revision or branch name: {rev:?}"),
        });
    }
    Ok(())
}

/// What a raw [`Repo::run`] exited with.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RawOutput {
    pub code: i32,
    pub stdout: Vec<u8>,
    pub stderr: String,
}

impl RawOutput {
    pub fn ok(&self) -> bool {
        self.code == 0
    }

    pub fn text(&self) -> String {
        String::from_utf8_lossy(&self.stdout).trim_end_matches(['\n', '\r']).to_string()
    }
}

/// `git init` at `dir` (created if missing), on `branch` when given.
pub async fn init(dir: &Path, branch: Option<&str>) -> Result<Repo> {
    tokio::fs::create_dir_all(dir)
        .await
        .map_err(|e| GitError::Io(format!("{}: {e}", dir.display())))?;
    let mut cmd = Cmd::new(dir, "init").arg("--quiet");
    if let Some(branch) = branch {
        check_rev("init", branch)?;
        cmd = cmd.arg(format!("--initial-branch={branch}"));
    }
    cmd.run().await?;
    Repo::discover(dir)
        .await?
        .ok_or_else(|| GitError::Parse(format!("{} is not a repository after init", dir.display())))
}

/// `git clone <url> <dest>`; `dest` must not exist yet. Never prompts for
/// credentials (a private repo without them fails).
pub async fn clone(url: &str, dest: &Path) -> Result<Repo> {
    if url.starts_with('-') {
        return Err(GitError::Parse(format!("not a repository address: {url}")));
    }
    let parent = dest.parent().filter(|p| !p.as_os_str().is_empty()).unwrap_or(Path::new("."));
    tokio::fs::create_dir_all(parent)
        .await
        .map_err(|e| GitError::Io(format!("{}: {e}", parent.display())))?;
    Cmd::new(parent, "clone").args(["--quiet", "--end-of-options"]).arg(url).arg(dest).run().await?;
    Repo::discover(dest)
        .await?
        .ok_or_else(|| GitError::Parse(format!("{} is not a repository after clone", dest.display())))
}

async fn read_blocking<T, F>(f: F) -> Result<T>
where
    T: Send + 'static,
    F: FnOnce() -> Result<T> + Send + 'static,
{
    crate::task::try_blocking(f, || GitError::Io("spawn_blocking failed".into())).await
}

impl Repo {
    /// Finds the repository containing `path` using pure-Rust `.git` discovery. `Ok(None)` when there is none.
    pub fn discover_blocking(path: &Path) -> Result<Option<Repo>> {
        Ok(read::discover_root(path)?.map(|root| Repo { root }))
    }

    /// Async wrapper around [`Repo::discover_blocking`].
    pub async fn discover(path: &Path) -> Result<Option<Repo>> {
        let path = path.to_path_buf();
        read_blocking(move || Self::discover_blocking(&path)).await
    }

    pub fn root(&self) -> &Path {
        &self.root
    }

    pub(crate) fn git(&self, subcommand: &str) -> Cmd<'_> {
        Cmd::new(&self.root, subcommand)
    }

    async fn rev_parse(&self, rev: &str) -> Result<Option<String>> {
        let out = self
            .git("rev-parse")
            .args(["--verify", "--quiet", "--end-of-options"])
            .arg(rev)
            .read()
            .output()
            .await?;
        Ok(if out.ok() { Some(out.text()) } else { None })
    }

    /// The commit HEAD points at; `None` before the first commit (pure Rust).
    pub async fn head(&self) -> Result<Option<String>> {
        let root = self.root.clone();
        read_blocking(move || read::head(&root)).await
    }

    /// Current checked-out branch name, or `None` when detached (pure Rust).
    pub async fn current_branch(&self) -> Result<Option<String>> {
        let root = self.root.clone();
        read_blocking(move || read::head_branch(&root)).await
    }

    /// Whether local branch `branch` exists (pure Rust).
    pub async fn branch_exists(&self, branch: &str) -> Result<bool> {
        let root = self.root.clone();
        let branch = branch.to_string();
        read_blocking(move || read::branch_exists(&root, &branch)).await
    }

    /// URL of remote `name` from `.git/config` (pure Rust).
    pub async fn remote_url(&self, name: &str) -> Result<Option<String>> {
        let root = self.root.clone();
        let name = name.to_string();
        read_blocking(move || read::remote_url(&root, &name)).await
    }

    /// Reads a global git config value without spawning `git`.
    pub fn global_config_value(section: &str, key: &str) -> Result<Option<String>> {
        read::global_config_value(section, key)
    }

    pub(crate) async fn require_commit(&self, command: &str, rev: &str) -> Result<String> {
        check_rev(command, rev)?;
        self.rev_parse(&format!("{rev}^{{commit}}")).await?.ok_or_else(|| GitError::Command {
            command: command.to_string(),
            stderr: format!("unknown revision: {rev}"),
        })
    }

    /// Resolves `rev` to a commit SHA, using pure-Rust fast path first and falling back
    /// to `git rev-parse` for complex revspecs (`~`, `^`, `:`, `@{}`).
    pub async fn commit_id(&self, rev: &str) -> Result<String> {
        check_rev("rev-parse", rev)?;
        let root = self.root.clone();
        let rev_owned = rev.to_string();
        if let Some(fast) = read_blocking(move || read::commit_id_fast(&root, &rev_owned)).await? {
            return Ok(fast);
        }
        self.require_commit("rev-parse", rev).await
    }

    async fn empty_tree(&self) -> Result<String> {
        Ok(self.git("hash-object").args(["-t", "tree", "--stdin"]).stdin(Vec::new()).run().await?.text())
    }

    async fn temp_index(&self) -> Result<TempIndex> {
        static COUNTER: AtomicU64 = AtomicU64::new(0);
        let root = self.root.clone();
        read_blocking(move || {
            let git_dir = read::git_dir(&root)?;
            let name = format!("vibevalley-index-{}-{}", std::process::id(), COUNTER.fetch_add(1, Ordering::Relaxed));
            let temp = TempIndex { path: git_dir.join(name) };
            // Starting from the real index keeps its stat cache, so git does not
            // have to re-hash every tracked file.
            let index = read::git_path(&root, Path::new("index"))?;
            match std::fs::copy(&index, &temp.path) {
                Ok(_) => {}
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => {}
                Err(e) => return Err(GitError::Io(format!("{}: {e}", index.display()))),
            }
            Ok(temp)
        })
        .await
    }

    pub async fn status(&self) -> Result<Status> {
        let out = self
            .git("status")
            .args(["--porcelain=v2", "--branch", "-z", "--untracked-files=all"])
            .read()
            .run()
            .await?;
        status::parse(&out.stdout)
    }

    pub fn status_blocking(&self) -> Result<Status> {
        block_on(self.status())
    }

    async fn untracked(&self, path: Option<&Path>) -> Result<Vec<PathBuf>> {
        let mut cmd = self.git("ls-files").args(["--others", "--exclude-standard", "-z"]).read();
        if let Some(path) = path {
            cmd = cmd.arg("--").arg(path);
        }
        let out = cmd.run().await?;
        Ok(split_nul(&out.stdout)
            // A trailing slash is an embedded repository, not a file.
            .filter(|p| !p.ends_with(b"/"))
            .map(path_from_bytes)
            .collect())
    }

    async fn raw_diff(&self, target: &DiffTarget, paths: &[&Path], ignore_whitespace: bool) -> Result<Vec<u8>> {
        const FORMAT: [&str; 6] = ["--patch", "--no-color", "--no-ext-diff", "--no-textconv", "--find-renames", "--default-prefix"];
        let mut temp_index = None;
        let mut cmd = match target {
            DiffTarget::Unstaged => self.git("diff").args(FORMAT),
            DiffTarget::Staged => self.git("diff").args(FORMAT).arg("--cached"),
            DiffTarget::Uncommitted => {
                let base = match self.head().await? {
                    Some(head) => head,
                    None => self.empty_tree().await?,
                };
                let mut untracked = Vec::new();
                for path in paths {
                    untracked.extend(self.untracked(Some(path)).await?);
                }
                if paths.is_empty() {
                    untracked = self.untracked(None).await?;
                }
                let mut cmd = self.git("diff").args(FORMAT).arg(base);
                if !untracked.is_empty() {
                    // Intent-to-add entries in a private index make git
                    // itself render untracked files as new-file diffs.
                    let temp = self.temp_index().await?;
                    self.git("add")
                        .arg("--intent-to-add")
                        .args(PATHSPEC_STDIN)
                        .env("GIT_INDEX_FILE", &temp.path)
                        .stdin(nul_list(&untracked))
                        .run()
                        .await?;
                    cmd = cmd.env("GIT_INDEX_FILE", &temp.path);
                    temp_index = Some(temp);
                }
                cmd
            }
            DiffTarget::Commit(rev) => {
                let commit = self.require_commit("show", rev).await?;
                self.git("show").args(FORMAT).args(["--format=", "--diff-merges=first-parent"]).arg(commit)
            }
            DiffTarget::Range { from, to } => {
                check_rev("diff", from)?;
                check_rev("diff", to)?;
                self.git("diff").args(FORMAT).arg(from).arg(to)
            }
        };
        if ignore_whitespace {
            cmd = cmd.arg("--ignore-all-space");
        }
        cmd = cmd.arg("--").args(paths);
        let out = cmd.read().run().await?;
        drop(temp_index);
        Ok(out.stdout)
    }

    pub async fn diff(&self, target: &DiffTarget, path: Option<&Path>) -> Result<Vec<FileDiff>> {
        self.diff_with_options(target, path, false).await
    }

    pub async fn diff_with_options(&self, target: &DiffTarget, path: Option<&Path>, ignore_whitespace: bool) -> Result<Vec<FileDiff>> {
        let paths: Vec<&Path> = path.into_iter().collect();
        let raw = self.raw_diff(target, &paths, ignore_whitespace).await?;
        Ok(diff::parse(&raw)?.into_iter().map(|f| f.diff).collect())
    }

    /// `path` limits the diff to one file (relative to the root). A renamed
    /// file limited to its new path shows up as added: git cannot see the
    /// old name through the path filter.
    pub fn diff_blocking(&self, target: &DiffTarget, path: Option<&Path>) -> Result<Vec<FileDiff>> {
        block_on(self.diff(target, path))
    }

    pub fn diff_blocking_with_options(&self, target: &DiffTarget, path: Option<&Path>, ignore_whitespace: bool) -> Result<Vec<FileDiff>> {
        block_on(self.diff_with_options(target, path, ignore_whitespace))
    }

    pub async fn stage(&self, paths: &[PathBuf]) -> Result<()> {
        if paths.is_empty() {
            return Ok(());
        }
        self.git("add").arg("--all").args(PATHSPEC_STDIN).stdin(nul_list(paths)).run().await?;
        Ok(())
    }

    pub fn stage_blocking(&self, paths: &[PathBuf]) -> Result<()> {
        block_on(self.stage(paths))
    }

    pub async fn unstage(&self, paths: &[PathBuf]) -> Result<()> {
        if paths.is_empty() {
            return Ok(());
        }
        let cmd = if self.head().await?.is_some() {
            self.git("reset").arg("--quiet").args(PATHSPEC_STDIN).arg("HEAD")
        } else {
            // Nothing to reset to before the first commit.
            self.git("rm").args(["--cached", "-r", "--quiet", "--ignore-unmatch"]).args(PATHSPEC_STDIN)
        };
        cmd.stdin(nul_list(paths)).run().await?;
        Ok(())
    }

    pub fn unstage_blocking(&self, paths: &[PathBuf]) -> Result<()> {
        block_on(self.unstage(paths))
    }

    pub async fn discard(&self, paths: &[PathBuf]) -> Result<()> {
        if paths.is_empty() {
            return Ok(());
        }
        let tracked = self.git("ls-files").arg("-z").arg("--").args(paths).read().run().await?;
        let tracked: BTreeSet<&[u8]> = split_nul(&tracked.stdout).collect();
        if !tracked.is_empty() {
            let list: Vec<PathBuf> = tracked.into_iter().map(path_from_bytes).collect();
            self.git("restore").arg("--worktree").args(PATHSPEC_STDIN).stdin(nul_list(&list)).run().await?;
        }
        self.git("clean").args(["--force", "-d", "--quiet", "--"]).args(paths).run().await?;
        // git removes the files it was pointed at but leaves the directories
        // that only existed to hold them.
        for path in paths {
            let mut dir = self.root.join(path);
            while dir.pop() && dir != self.root && dir.starts_with(&self.root) {
                if tokio::fs::remove_dir(&dir).await.is_err() {
                    break;
                }
            }
        }
        Ok(())
    }

    /// Throws away working-tree changes (and removes untracked files) for
    /// these paths. Destructive. Tracked files go back to their staged
    /// content; staged changes are kept.
    pub fn discard_blocking(&self, paths: &[PathBuf]) -> Result<()> {
        block_on(self.discard(paths))
    }

    /// Re-reads the diff the hunk came from and cuts the hunk's exact bytes
    /// out of it, so content that is not valid UTF-8 survives the round trip
    /// and a stale hunk is refused instead of misapplied.
    async fn hunk_patch(&self, target: DiffTarget, file: &FileDiff, hunk: &Hunk) -> Result<Vec<u8>> {
        let stale = |why: &str| GitError::Command {
            command: "apply".into(),
            stderr: format!("{why}; refresh the diff and try again"),
        };
        let mut paths: Vec<&Path> = Vec::new();
        for path in [&file.old_path, &file.new_path].into_iter().flatten() {
            if !paths.contains(&path.as_path()) {
                paths.push(path);
            }
        }
        if paths.is_empty() {
            return Err(stale("the diff names no file"));
        }
        let raw = self.raw_diff(&target, &paths, false).await?;
        let parsed = diff::parse(&raw)?;
        let current: &ParsedFile = parsed
            .iter()
            .find(|f| f.diff.old_path == file.old_path && f.diff.new_path == file.new_path)
            .ok_or_else(|| stale("the file no longer has this change"))?;
        let at = current
            .diff
            .hunks
            .iter()
            .position(|h| h == hunk)
            .ok_or_else(|| stale("the hunk no longer matches the file"))?;

        let mut patch = Vec::new();
        if matches!(current.diff.change, Change::Added | Change::Deleted) {
            // Creation and deletion need git's extended header to apply.
            patch.extend_from_slice(&raw[current.header.clone()]);
        } else {
            // A plain two-line header: of a staged rename or mode change,
            // only the content hunk is to be applied, at the current name.
            let line = current.new_name_line.clone().ok_or_else(|| stale("the file has no text diff"))?;
            let new_name = &raw[line][4..];
            let old_name: Vec<u8> = if let Some(rest) = new_name.strip_prefix(b"\"b/") {
                [b"\"a/", rest].concat()
            } else if let Some(rest) = new_name.strip_prefix(b"b/") {
                [b"a/", rest].concat()
            } else {
                new_name.to_vec()
            };
            patch.extend_from_slice(b"--- ");
            patch.extend_from_slice(&old_name);
            patch.extend_from_slice(b"\n+++ ");
            patch.extend_from_slice(new_name);
            patch.push(b'\n');
        }
        patch.extend_from_slice(&raw[current.hunks[at].clone()]);
        if !patch.ends_with(b"\n") {
            patch.push(b'\n');
        }
        Ok(patch)
    }

    async fn apply(&self, flags: &[&str], hunk: &Hunk, patch: Vec<u8>) -> Result<()> {
        let mut cmd = self.git("apply").args(flags).arg("--whitespace=nowarn");
        if !hunk.lines.iter().any(|l| l.kind == LineKind::Context) {
            cmd = cmd.arg("--unidiff-zero");
        }
        cmd.arg("-").stdin(patch).run().await?;
        Ok(())
    }

    pub async fn stage_hunk(&self, file: &FileDiff, hunk: &Hunk) -> Result<()> {
        let patch = self.hunk_patch(DiffTarget::Unstaged, file, hunk).await?;
        self.apply(&["--cached"], hunk, patch).await
    }

    /// `file` and `hunk` must come from a `DiffTarget::Unstaged` diff.
    pub fn stage_hunk_blocking(&self, file: &FileDiff, hunk: &Hunk) -> Result<()> {
        block_on(self.stage_hunk(file, hunk))
    }

    pub async fn unstage_hunk(&self, file: &FileDiff, hunk: &Hunk) -> Result<()> {
        let patch = self.hunk_patch(DiffTarget::Staged, file, hunk).await?;
        self.apply(&["--cached", "--reverse"], hunk, patch).await
    }

    /// `file` and `hunk` must come from a `DiffTarget::Staged` diff.
    pub fn unstage_hunk_blocking(&self, file: &FileDiff, hunk: &Hunk) -> Result<()> {
        block_on(self.unstage_hunk(file, hunk))
    }

    pub async fn discard_hunk(&self, file: &FileDiff, hunk: &Hunk) -> Result<()> {
        let patch = self.hunk_patch(DiffTarget::Unstaged, file, hunk).await?;
        self.apply(&["--reverse"], hunk, patch).await
    }

    /// Reverts one unstaged hunk in the working tree. Destructive.
    pub fn discard_hunk_blocking(&self, file: &FileDiff, hunk: &Hunk) -> Result<()> {
        block_on(self.discard_hunk(file, hunk))
    }

    pub async fn commit(&self, message: &str) -> Result<String> {
        self.git("commit")
            .args(["--quiet", "--file=-"])
            .stdin(message.as_bytes())
            .user_facing()
            .run()
            .await?;
        self.head().await?.ok_or_else(|| GitError::Parse("no HEAD after commit".into()))
    }

    /// Commits the index. Returns the new commit id.
    pub fn commit_blocking(&self, message: &str) -> Result<String> {
        block_on(self.commit(message))
    }

    /// Stages every change in the working tree (new, modified, deleted;
    /// ignored files stay out) and commits it. `None` when there was nothing
    /// to commit.
    pub async fn commit_all(&self, message: &str) -> Result<Option<String>> {
        self.git("add").args(["--all", "--", "."]).run().await?;
        let staged = self.git("diff").args(["--cached", "--quiet"]).output().await?;
        if staged.ok() {
            return Ok(None);
        }
        self.commit(message).await.map(Some)
    }

    /// Returns `true` when the working tree or index has uncommitted or untracked non-ignored changes.
    pub async fn has_uncommitted(&self) -> Result<bool> {
        Ok(!self.status().await?.entries.is_empty())
    }

    /// Stashes all tracked and untracked (non-ignored) changes cleanly, returning the stash commit SHA or `None` when clean.
    pub async fn stash_push(&self, message: &str) -> Result<Option<String>> {
        if !self.has_uncommitted().await? {
            return Ok(None);
        }
        self.git("stash")
            .args(["push", "--include-untracked", "-m", message])
            .user_facing()
            .run()
            .await?;
        self.rev_parse("refs/stash").await
    }

    pub async fn log(&self, rev: Option<&str>, skip: usize, limit: usize) -> Result<Vec<Commit>> {
        let rev = match rev {
            Some(rev) => {
                check_rev("log", rev)?;
                rev.to_string()
            }
            None => match self.head().await? {
                Some(head) => head,
                None => return Ok(Vec::new()),
            },
        };
        self.log_of(&["--end-of-options", &rev], skip, limit).await
    }

    /// What `git diff HEAD --numstat` adds up to; none before the first commit.
    pub async fn line_changes(&self) -> Result<LineChanges> {
        if self.head().await?.is_none() {
            return Ok(LineChanges::default());
        }
        let out = self.git("diff").args(["--numstat", "HEAD", "--"]).read().run().await?;
        let mut sum = LineChanges::default();
        for line in String::from_utf8_lossy(&out.stdout).lines() {
            let mut cols = line.split('\t');
            let (Some(added), Some(removed)) = (cols.next(), cols.next()) else { continue };
            sum.added = sum.added.saturating_add(added.parse().unwrap_or(0));
            sum.removed = sum.removed.saturating_add(removed.parse().unwrap_or(0));
        }
        Ok(sum)
    }

    /// Synchronous wrapper around [`Repo::line_changes`].
    pub fn line_changes_blocking(&self) -> Result<LineChanges> {
        block_on(self.line_changes())
    }

    pub fn log_blocking(&self, rev: Option<&str>, skip: usize, limit: usize) -> Result<Vec<Commit>> {
        block_on(self.log(rev, skip, limit))
    }

    /// Commits reachable from any ref (`git log --all`), newest first.
    pub async fn log_all(&self, skip: usize, limit: usize) -> Result<Vec<Commit>> {
        if self.head().await?.is_none() && self.branches().await?.is_empty() {
            return Ok(Vec::new());
        }
        self.log_of(&["--all"], skip, limit).await
    }

    /// Any git command in this repository, for what the typed calls do not
    /// cover. Runs with the same isolated environment; never fails on a
    /// non-zero exit, which is in the result.
    pub async fn run(&self, args: &[&str]) -> Result<RawOutput> {
        let (first, rest) = args.split_first().ok_or_else(|| GitError::Parse("no git subcommand".into()))?;
        let out = self.git(first).args(rest).output().await?;
        Ok(RawOutput {
            code: out.code,
            stdout: out.stdout,
            stderr: out.stderr,
        })
    }

    async fn log_of(&self, revs: &[&str], skip: usize, limit: usize) -> Result<Vec<Commit>> {
        let out = self
            .git("log")
            .args(["-z", "--format=%H%x1f%h%x1f%P%x1f%an%x1f%ae%x1f%at%x1f%s%x1f%b"])
            .arg(format!("--skip={skip}"))
            .arg(format!("--max-count={limit}"))
            .args(revs)
            .arg("--")
            .read()
            .run()
            .await?;
        let mut commits = Vec::new();
        for record in split_nul(&out.stdout) {
            let text = String::from_utf8_lossy(record);
            let fields: Vec<&str> = text.splitn(8, '\x1f').collect();
            let [id, short_id, parents, name, email, time, summary, body] = fields[..] else {
                return Err(GitError::Parse(format!("log record: {text}")));
            };
            commits.push(Commit {
                id: id.trim().to_string(),
                short_id: short_id.to_string(),
                parents: parents.split_whitespace().map(str::to_string).collect(),
                author_name: name.to_string(),
                author_email: email.to_string(),
                time: time.parse().map_err(|_| GitError::Parse(format!("commit time: {time}")))?,
                summary: summary.to_string(),
                body: body.trim_end().to_string(),
            });
        }
        Ok(commits)
    }

    /// Local branches first, then remote-tracking ones, each sorted by name (pure Rust).
    pub fn branches_blocking(&self) -> Result<Vec<Branch>> {
        read::branches(&self.root)
    }

    pub async fn branches(&self) -> Result<Vec<Branch>> {
        let root = self.root.clone();
        read_blocking(move || read::branches(&root)).await
    }

    pub async fn checkout(&self, branch: &str) -> Result<()> {
        check_rev("switch", branch)?;
        self.git("switch").arg("--quiet").arg(branch).user_facing().run().await?;
        Ok(())
    }

    pub fn checkout_blocking(&self, branch: &str) -> Result<()> {
        block_on(self.checkout(branch))
    }

    pub async fn create_branch(&self, name: &str, base: Option<&str>) -> Result<()> {
        check_rev("branch", name)?;
        let mut cmd = self.git("branch").arg(name);
        if let Some(base) = base {
            check_rev("branch", base)?;
            cmd = cmd.arg(base);
        }
        cmd.run().await?;
        Ok(())
    }

    pub async fn delete_branch(&self, branch: &str) -> Result<()> {
        check_rev("branch", branch)?;
        if self.branch_exists(branch).await? {
            self.git("branch").args(["-D", "--"]).arg(branch).run().await?;
        }
        Ok(())
    }

    /// Deletes `branch` when every commit on it is already reachable from `into`.
    pub async fn delete_branch_if_merged(&self, branch: &str, into: &str) -> Result<bool> {
        if !self.branch_exists(branch).await? || self.has_unmerged(branch, into).await? {
            return Ok(false);
        }
        check_rev("branch", branch)?;
        self.git("branch").args(["-D", "--"]).arg(branch).run().await?;
        Ok(true)
    }

    /// Content of a file at a revision (`None` rev = index).
    pub async fn show_file(&self, rev: Option<&str>, path: &Path) -> Result<Vec<u8>> {
        let mut object = Vec::new();
        if let Some(rev) = rev {
            check_rev("cat-file", rev)?;
            object.extend_from_slice(rev.as_bytes());
        }
        object.push(b':');
        object.extend_from_slice(path_bytes(path));
        let out = self.git("cat-file").arg("blob").arg(path_from_bytes(&object)).read().run().await?;
        Ok(out.stdout)
    }

    pub fn show_file_blocking(&self, rev: Option<&str>, path: &Path) -> Result<Vec<u8>> {
        block_on(self.show_file(rev, path))
    }

    pub async fn fetch(&self) -> Result<()> {
        self.git("fetch").args(["--prune"]).user_facing().run().await?;
        Ok(())
    }

    pub fn fetch_blocking(&self) -> Result<()> {
        block_on(self.fetch())
    }

    pub async fn pull(&self) -> Result<()> {
        self.git("pull").args(["--ff-only"]).user_facing().run().await?;
        Ok(())
    }

    pub fn pull_blocking(&self) -> Result<()> {
        block_on(self.pull())
    }

    pub async fn commit_files(&self, rev: &str) -> Result<Vec<crate::git::CommitFile>> {
        let commit = self.require_commit("show", rev).await?;
        let out = self
            .git("show")
            .args(["--format=", "--name-status", "--diff-merges=first-parent", "-z"])
            .arg(commit)
            .read()
            .run()
            .await?;
        let mut parts = split_nul(&out.stdout);
        let mut files = Vec::new();
        while let Some(status_bytes) = parts.next() {
            let status = String::from_utf8_lossy(status_bytes);
            let Some(first) = status.chars().next() else { continue };
            let (change, takes_two) = match first {
                'A' => (crate::git::Change::Added, false),
                'D' => (crate::git::Change::Deleted, false),
                'M' => (crate::git::Change::Modified, false),
                'R' => (crate::git::Change::Renamed, true),
                'C' => (crate::git::Change::Copied, true),
                'T' => (crate::git::Change::TypeChanged, false),
                'U' => (crate::git::Change::Conflicted, false),
                _ => (crate::git::Change::Modified, false),
            };
            let Some(p1) = parts.next() else { break };
            let path = if takes_two {
                let Some(p2) = parts.next() else { break };
                path_from_bytes(p2)
            } else {
                path_from_bytes(p1)
            };
            files.push(crate::git::CommitFile { path, change });
        }
        Ok(files)
    }

    pub fn commit_files_blocking(&self, rev: &str) -> Result<Vec<crate::git::CommitFile>> {
        block_on(self.commit_files(rev))
    }

    /// Lists the main checkout and all linked worktrees (pure Rust).
    pub fn worktrees_blocking(&self) -> Result<Vec<Worktree>> {
        read::worktrees(&self.root)
    }

    pub async fn worktrees(&self) -> Result<Vec<Worktree>> {
        let root = self.root.clone();
        read_blocking(move || read::worktrees(&root)).await
    }

    /// Reads `git status` for the main checkout and all linked worktrees on the shared
    /// Tokio runtime with bounded per-call and process-wide subprocess concurrency,
    /// preserving the deterministic worktree order returned by [`Self::worktrees`].
    pub async fn worktree_statuses(&self, max_concurrency: usize) -> Result<Vec<(Worktree, Result<Status>)>> {
        let worktrees = self.worktrees().await?;
        if worktrees.is_empty() {
            return Ok(Vec::new());
        }
        let limit = max_concurrency.clamp(1, crate::git::cmd::MAX_CONCURRENT_GIT_SUBPROCESSES);
        let sem = std::sync::Arc::new(tokio::sync::Semaphore::new(limit));
        let mut set = tokio::task::JoinSet::new();
        for (idx, wt) in worktrees.into_iter().enumerate() {
            let sem = std::sync::Arc::clone(&sem);
            set.spawn(async move {
                let _permit = sem.acquire_owned().await.ok();
                let status = Repo { root: wt.path.clone() }.status().await;
                (idx, wt, status)
            });
        }
        let mut indexed = Vec::new();
        while let Some(joined) = set.join_next().await {
            let (idx, wt, status) = joined.map_err(|e| GitError::Io(format!("worktree status task failed: {e}")))?;
            indexed.push((idx, wt, status));
        }
        indexed.sort_by_key(|(idx, _, _)| *idx);
        Ok(indexed.into_iter().map(|(_, wt, status)| (wt, status)).collect())
    }

    pub async fn worktree_add(&self, path: &Path, branch: &str, base: Option<&str>) -> Result<Repo> {
        check_rev("worktree", branch)?;
        let mut cmd = self.git("worktree").args(["add", "--quiet", "-b", branch, "--"]).arg(path);
        if let Some(base) = base {
            check_rev("worktree", base)?;
            cmd = cmd.arg(base);
        }
        cmd.user_facing().run().await?;
        let root = self.root.join(path);
        let root = tokio::fs::canonicalize(&root)
            .await
            .map_err(|e| GitError::Io(format!("{}: {e}", root.display())))?;
        Ok(Repo { root })
    }

    /// Creates a worktree at `path` on a new branch `branch` cut from `base`
    /// (default HEAD). Returns a `Repo` rooted at the new worktree.
    pub fn worktree_add_blocking(&self, path: &Path, branch: &str, base: Option<&str>) -> Result<Repo> {
        block_on(self.worktree_add(path, branch, base))
    }

    /// Creates a worktree at `path` on the existing `branch`.
    pub async fn worktree_add_on(&self, path: &Path, branch: &str) -> Result<Repo> {
        check_rev("worktree", branch)?;
        self.git("worktree")
            .args(["add", "--quiet", "--"])
            .arg(path)
            .arg(branch)
            .user_facing()
            .run()
            .await?;
        let root = self.root.join(path);
        let root = tokio::fs::canonicalize(&root)
            .await
            .map_err(|e| GitError::Io(format!("{}: {e}", root.display())))?;
        Ok(Repo { root })
    }

    pub async fn worktree_remove(&self, path: &Path, force: bool) -> Result<()> {
        let mut cmd = self.git("worktree").arg("remove");
        if force {
            cmd = cmd.arg("--force");
        }
        cmd.arg("--").arg(path).run().await?;
        Ok(())
    }

    pub fn worktree_remove_blocking(&self, path: &Path, force: bool) -> Result<()> {
        block_on(self.worktree_remove(path, force))
    }

    pub async fn worktree_prune(&self) -> Result<()> {
        self.git("worktree").arg("prune").run().await?;
        Ok(())
    }

    /// Trial merge of `branch` into HEAD without touching the working tree.
    pub async fn merge_check(&self, branch: &str) -> Result<MergeCheck> {
        let theirs = self.require_commit("merge", branch).await?;
        let Some(ours) = self.head().await? else {
            // An unborn branch simply takes the other history.
            return Ok(MergeCheck::Clean);
        };
        self.trial_merge(&ours, &theirs).await
    }

    /// Trial merge of `branch` into `base` (any two revisions), touching
    /// neither the working tree nor any ref.
    pub async fn merge_check_between(&self, base: &str, branch: &str) -> Result<MergeCheck> {
        let ours = self.require_commit("merge", base).await?;
        let theirs = self.require_commit("merge", branch).await?;
        self.trial_merge(&ours, &theirs).await
    }

    /// Merges `branch` into the local branch `target` without checking it
    /// out: fast-forwards when it can, else writes a merge commit from
    /// `git merge-tree`. Refuses when `target` is checked out in any
    /// worktree (moving its ref would leave that worktree behind; merge
    /// there instead) or when the merge would conflict. Returns the new tip.
    pub async fn merge_into(&self, target: &str, branch: &str, message: &str) -> Result<String> {
        let target_ref = format!("refs/heads/{target}");
        let ours = self.require_commit("merge", &target_ref).await?;
        let theirs = self.require_commit("merge", branch).await?;
        if let Some(wt) = self.worktrees().await?.into_iter().find(|w| w.branch.as_deref() == Some(target)) {
            return Err(GitError::Command {
                command: "merge".into(),
                stderr: format!("{target} is checked out in {}; merge there", wt.path.display()),
            });
        }
        let tip = match self.trial_merge(&ours, &theirs).await? {
            MergeCheck::UpToDate => return Ok(ours),
            MergeCheck::Conflicts(paths) => {
                let list: Vec<String> = paths.iter().map(|p| p.display().to_string()).collect();
                return Err(GitError::Command {
                    command: "merge".into(),
                    stderr: format!("merge would conflict in: {}", list.join(", ")),
                });
            }
            MergeCheck::Clean => {
                let ff = self.git("merge-base").args(["--is-ancestor", &ours, &theirs]).read().output().await?;
                if ff.code == 0 {
                    theirs.clone()
                } else {
                    let tree = self
                        .git("merge-tree")
                        .args(["--write-tree", "--no-messages", &ours, &theirs])
                        .read()
                        .run()
                        .await?
                        .text();
                    let tree = tree.lines().next().unwrap_or_default().to_string();
                    self.git("commit-tree")
                        .arg(&tree)
                        .args(["-p", &ours, "-p", &theirs])
                        .stdin(format!("{message}\n"))
                        .user_facing()
                        .run()
                        .await?
                        .text()
                }
            }
        };
        // Compare-and-swap: fails if the branch moved since `ours` was read.
        self.git("update-ref").args(["-m", message, &target_ref, &tip, &ours]).run().await?;
        Ok(tip)
    }

    pub(crate) async fn trial_merge(&self, ours: &str, theirs: &str) -> Result<MergeCheck> {
        let ancestor = self.git("merge-base").args(["--is-ancestor", theirs, ours]).read().output().await?;
        match ancestor.code {
            0 => return Ok(MergeCheck::UpToDate),
            1 => {}
            _ => return Err(failure("merge-base", &ancestor)),
        }
        let out = self
            .git("merge-tree")
            .args(["--write-tree", "-z", "--name-only", "--no-messages", ours, theirs])
            .read()
            .output()
            .await?;
        match out.code {
            0 => Ok(MergeCheck::Clean),
            1 => {
                // `<tree>\0<conflicted path>\0...`
                let paths: BTreeSet<PathBuf> = split_nul(&out.stdout).skip(1).map(path_from_bytes).collect();
                Ok(MergeCheck::Conflicts(paths.into_iter().collect()))
            }
            _ => Err(failure("merge-tree", &out)),
        }
    }

    /// Merges `branch` into HEAD. Fails (and leaves the tree untouched) when
    /// `merge_check` would report conflicts. Returns the resulting HEAD.
    pub async fn merge(&self, branch: &str, message: Option<&str>) -> Result<String> {
        match self.merge_check(branch).await? {
            MergeCheck::Conflicts(paths) => {
                let list: Vec<String> = paths.iter().map(|p| p.display().to_string()).collect();
                return Err(GitError::Command {
                    command: "merge".into(),
                    stderr: format!("merge would conflict in: {}", list.join(", ")),
                });
            }
            MergeCheck::UpToDate => {
                return self.head().await?.ok_or_else(|| GitError::Parse("no HEAD".into()));
            }
            MergeCheck::Clean => {}
        }
        let mut cmd = self.git("merge").args(["--quiet", "--no-edit"]);
        if let Some(message) = message {
            cmd = cmd.arg("-m").arg(message);
        }
        let out = cmd.arg(branch).user_facing().output().await?;
        if !out.ok() {
            // E.g. a hook rejected it, or the tree changed since the check.
            if self.rev_parse("MERGE_HEAD").await?.is_some() {
                let _ = self.git("merge").arg("--abort").output().await;
            }
            return Err(failure("merge", &out));
        }
        self.head().await?.ok_or_else(|| GitError::Parse("no HEAD after merge".into()))
    }

    pub async fn worktree_tree(&self) -> Result<String> {
        let temp = self.temp_index().await?;
        self.git("add").arg("--all").env("GIT_INDEX_FILE", &temp.path).run().await?;
        Ok(self.git("write-tree").env("GIT_INDEX_FILE", &temp.path).run().await?.text())
    }

    pub async fn tree_id(&self, rev: &str) -> Result<String> {
        check_rev("rev-parse", rev)?;
        self.rev_parse(&format!("{rev}^{{tree}}"))
            .await?
            .ok_or_else(|| GitError::Parse(format!("no tree for {rev}")))
    }

    pub async fn merge_base(&self, a: &str, b: &str) -> Result<String> {
        check_rev("merge-base", a)?;
        check_rev("merge-base", b)?;
        Ok(self.git("merge-base").args([a, b]).read().run().await?.text())
    }

    /// Files changed on `HEAD` since it forked from `base`.
    pub async fn changed_files(&self, base: &str) -> Result<Vec<String>> {
        let from = self.merge_base(base, "HEAD").await?;
        let out = self.git("diff").args(["--name-only", "-z", &from, "HEAD", "--"]).read().run().await?;
        Ok(split_nul(&out.stdout).map(|b| path_from_bytes(b).to_string_lossy().into_owned()).collect())
    }

    /// Whether `branch` has commits that `into` does not.
    pub async fn has_unmerged(&self, branch: &str, into: &str) -> Result<bool> {
        check_rev("merge-base", branch)?;
        check_rev("merge-base", into)?;
        let out = self.git("merge-base").args(["--is-ancestor", branch, into]).read().output().await?;
        match out.code {
            0 => Ok(false),
            1 => Ok(true),
            _ => Err(failure("merge-base", &out)),
        }
    }

    pub async fn commits_between(&self, from: &str, to: &str) -> Result<usize> {
        check_rev("rev-list", from)?;
        check_rev("rev-list", to)?;
        let out = self.git("rev-list").arg("--count").arg(format!("{from}..{to}")).read().run().await?;
        Ok(out.text().parse().unwrap_or(0))
    }

    pub async fn check_ref_format(&self, refname: &str) -> Result<bool> {
        let out = self.git("check-ref-format").arg(refname).read().output().await?;
        Ok(out.ok())
    }

    pub async fn contains_commit(&self, branch: &str, commit: &str) -> Result<bool> {
        check_rev("merge-base", branch)?;
        check_rev("merge-base", commit)?;
        if self.rev_parse(&format!("{commit}^{{commit}}")).await?.is_none() || self.rev_parse(&format!("{branch}^{{commit}}")).await?.is_none() {
            return Ok(false);
        }
        let out = self.git("merge-base").args(["--is-ancestor", commit, branch]).read().output().await?;
        match out.code {
            0 => Ok(true),
            1 => Ok(false),
            _ => Err(failure("merge-base", &out)),
        }
    }

    pub async fn retain_review(&self, base: &str, tree: &str) -> Result<()> {
        let base = self.require_commit("review", base).await?;
        let tree = self.tree_id(tree).await?;
        self.git("update-ref")
            .arg("--stdin")
            .stdin(format!(
                "update refs/vibevalley/reviews/bases/{base} {base}\nupdate refs/vibevalley/reviews/trees/{tree} {tree}\n"
            ))
            .run()
            .await?;
        Ok(())
    }

    /// Records the full working-tree state (tracked + untracked) as a commit
    /// under `refs/vibevalley/snapshots/` without touching HEAD, the index or the
    /// working tree. Returns the snapshot commit id.
    pub async fn snapshot(&self, label: &str) -> Result<String> {
        let tree = self.worktree_tree().await?;

        let subject: String = label.chars().map(|c| if c.is_control() { ' ' } else { c }).collect();
        let mut cmd = self.git("commit-tree").arg("--no-gpg-sign").arg(&tree);
        if let Some(head) = self.head().await? {
            cmd = cmd.arg("-p").arg(head);
        }
        // Snapshots are VibeValley's bookkeeping, not the user's commits: they
        // must work without a configured identity.
        for who in ["AUTHOR", "COMMITTER"] {
            cmd = cmd
                .env(format!("GIT_{who}_NAME"), "VibeValley")
                .env(format!("GIT_{who}_EMAIL"), "vibevalley@localhost");
        }
        let id = cmd.stdin(format!("{subject}\n")).run().await?.text();

        let slug: String = label
            .chars()
            .map(|c| if c.is_ascii_alphanumeric() || c == '-' || c == '_' { c } else { '-' })
            .take(60)
            .collect();
        let slug = if slug.is_empty() { "snapshot".to_string() } else { slug };
        // The commit id keeps refs for the same label apart.
        self.git("update-ref").arg(format!("{SNAPSHOT_REFS}/{slug}/{id}")).arg(&id).run().await?;
        Ok(id)
    }

    /// Snapshots made by `snapshot`, newest first.
    pub async fn snapshots(&self) -> Result<Vec<Snapshot>> {
        let out = self
            .git("for-each-ref")
            .arg("--sort=-committerdate")
            .arg("--format=%(objectname)%00%(refname)%00%(committerdate:unix)%00%(contents:subject)")
            .arg(SNAPSHOT_REFS)
            .read()
            .run()
            .await?;
        let mut snapshots = Vec::new();
        for line in out.stdout.split(|b| *b == b'\n').filter(|l| !l.is_empty()) {
            let text = String::from_utf8_lossy(line);
            let fields: Vec<&str> = text.splitn(4, '\0').collect();
            let [id, ref_name, time, label] = fields[..] else {
                return Err(GitError::Parse(format!("snapshot record: {text}")));
            };
            snapshots.push(Snapshot {
                id: id.to_string(),
                label: label.to_string(),
                time: time.parse().unwrap_or(0),
                ref_name: ref_name.to_string(),
            });
        }
        Ok(snapshots)
    }

    /// Drops the ref(s) keeping a snapshot alive. The commit itself goes
    /// away with git's next garbage collection.
    pub async fn delete_snapshot(&self, id: &str) -> Result<()> {
        for snapshot in self.snapshots().await?.into_iter().filter(|s| s.id == id) {
            self.git("update-ref").arg("-d").arg(&snapshot.ref_name).run().await?;
        }
        Ok(())
    }

    /// Restores the working tree to a snapshot made by `snapshot`: files are
    /// rewritten to their snapshot content and non-ignored files that the
    /// snapshot does not have are removed. HEAD and the index stay as they
    /// are. Destructive.
    pub async fn restore_snapshot(&self, id: &str) -> Result<()> {
        let commit = self.require_commit("read-tree", id).await?;
        let temp = self.temp_index().await?;
        // First make the private index describe what is on disk now, so
        // read-tree knows which files to remove and which are unchanged.
        self.git("add").arg("--all").env("GIT_INDEX_FILE", &temp.path).run().await?;
        self.git("read-tree")
            .args(["--reset", "-u"])
            .arg(commit)
            .env("GIT_INDEX_FILE", &temp.path)
            .run()
            .await?;
        Ok(())
    }
}
