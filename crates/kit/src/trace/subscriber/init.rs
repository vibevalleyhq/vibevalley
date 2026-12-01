use std::io::{self, Write};

use tracing_subscriber::fmt::MakeWriter;

use crate::core::secret::global_redactor;

/// Writer wrapper that scrubs secrets using [`global_redactor`] before forwarding bytes.
/// Buffers an event's formatted bytes until `flush` or `Drop` so patterns split across
/// small `fmt::Write` chunks are still caught intact.
pub struct RedactingWriter<W: Write> {
    inner: W,
    buf: Vec<u8>,
}

impl<W: Write> RedactingWriter<W> {
    pub fn new(inner: W) -> Self {
        Self { inner, buf: Vec::new() }
    }

    fn flush_redacted(&mut self) -> io::Result<()> {
        if self.buf.is_empty() {
            return Ok(());
        }
        let redactor = global_redactor();
        let text = String::from_utf8_lossy(&self.buf);
        let mut count = 0u32;
        let clean = redactor.redact_cow(&text, &mut count);
        self.inner.write_all(clean.as_bytes())?;
        self.buf.clear();
        Ok(())
    }
}

impl<W: Write> Write for RedactingWriter<W> {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        self.buf.extend_from_slice(buf);
        if buf.contains(&b'\n') {
            self.flush_redacted()?;
        }
        Ok(buf.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        self.flush_redacted()?;
        self.inner.flush()
    }
}

impl<W: Write> Drop for RedactingWriter<W> {
    fn drop(&mut self) {
        let _ = self.flush_redacted();
    }
}

/// [`MakeWriter`] adapter that wraps every inner writer in [`RedactingWriter`].
#[derive(Clone, Copy, Default)]
pub struct RedactingMakeWriter<M = fn() -> io::Stderr> {
    inner: M,
}

impl RedactingMakeWriter<fn() -> io::Stderr> {
    pub fn stderr() -> Self {
        Self { inner: io::stderr }
    }
}

impl<M> RedactingMakeWriter<M> {
    pub fn new(inner: M) -> Self {
        Self { inner }
    }
}

impl<'a, M> MakeWriter<'a> for RedactingMakeWriter<M>
where
    M: MakeWriter<'a>,
{
    type Writer = RedactingWriter<M::Writer>;

    fn make_writer(&'a self) -> Self::Writer {
        RedactingWriter::new(self.inner.make_writer())
    }
}

/// Initializes the global `tracing_subscriber` stderr formatter using the first
/// non-empty environment variable in `env_vars`, falling back to `default_level`,
/// with unified secret redaction on stderr output.
pub fn init_subscriber(env_vars: &[&str], default_level: &str) {
    let spec = env_vars
        .iter()
        .find_map(|name| std::env::var(name).ok().filter(|v| !v.is_empty()))
        .unwrap_or_else(|| default_level.to_owned());
    let filter = tracing_subscriber::EnvFilter::try_new(&spec).unwrap_or_else(|_| tracing_subscriber::EnvFilter::new(default_level));
    let _ = tracing_subscriber::fmt()
        .with_env_filter(filter)
        .with_writer(RedactingMakeWriter::stderr())
        .try_init();
}

#[cfg(test)]
mod tests {
    use std::sync::{Arc, Mutex};

    use super::*;

    #[derive(Clone, Default)]
    struct SharedBuf(Arc<Mutex<Vec<u8>>>);

    struct BufGuard(Arc<Mutex<Vec<u8>>>);

    impl Write for BufGuard {
        fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
            self.0.lock().unwrap().extend_from_slice(buf);
            Ok(buf.len())
        }

        fn flush(&mut self) -> io::Result<()> {
            Ok(())
        }
    }

    impl<'a> MakeWriter<'a> for SharedBuf {
        type Writer = BufGuard;

        fn make_writer(&'a self) -> Self::Writer {
            BufGuard(self.0.clone())
        }
    }

    #[test]
    fn redacting_writer_scrubs_tracing_events_before_output() {
        let buf = SharedBuf::default();
        let subscriber = tracing_subscriber::fmt()
            .with_ansi(false)
            .with_writer(RedactingMakeWriter::new(buf.clone()))
            .finish();
        tracing::subscriber::with_default(subscriber, || {
            tracing::info!(api_key = "sk-fake-trace-secret-1234", "token sk-fake-trace-secret-5678");
        });
        let rendered = String::from_utf8(buf.0.lock().unwrap().clone()).unwrap();
        assert!(rendered.contains("[REDACTED]"), "expected redaction in: {rendered}");
        assert!(!rendered.contains("sk-fake-trace-secret-1234"), "secret leaked: {rendered}");
        assert!(!rendered.contains("sk-fake-trace-secret-5678"), "secret leaked: {rendered}");
    }
}
