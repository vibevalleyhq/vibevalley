//! `vibevalley-server`: standalone binary entrypoint. `--ready-json` prints
//! `{"url","pid"}` once listening, `--database-url <URL>` overrides the
//! database URL, and `--storage-url <URL>` overrides `VIBEVALLEY_STORAGE_URL`.
//! Remaining configuration reads environment variables via
//! [`vibevalley_server::Config::from_env`].

#[cfg(not(feature = "loom"))]
#[global_allocator]
static GLOBAL: mimalloc::MiMalloc = mimalloc::MiMalloc;

#[derive(Debug, thiserror::Error)]
enum CliBootError {
    #[error("--database-url requires a URL")]
    MissingDatabaseUrl,
    #[error("--database-url requires a non-empty URL")]
    EmptyDatabaseUrl,
    #[error("--storage-url requires a URL")]
    MissingStorageUrl,
    #[error("--storage-url requires a non-empty URL")]
    EmptyStorageUrl,
    #[error("unknown flag {0}")]
    UnknownFlag(String),
    #[error(transparent)]
    Env(#[from] vibevalley_env::env::EnvError),
    #[error("the storage: {0}")]
    Storage(#[source] vibevalley_server::storage::StorageError),
    #[error("{0}")]
    AppStart(String),
    #[error(transparent)]
    Addr(#[from] std::net::AddrParseError),
    #[error("listening on {addr}: {source}")]
    Listen {
        addr: std::net::SocketAddr,
        #[source]
        source: std::io::Error,
    },
    #[error("server.json: {0}")]
    Announce(#[source] std::io::Error),
}

struct Flags {
    ready_json: bool,
    database_url: Option<String>,
    storage_url: Option<String>,
}

fn flags() -> Result<Flags, CliBootError> {
    let mut f = Flags {
        ready_json: false,
        database_url: None,
        storage_url: None,
    };
    let mut args = std::env::args().skip(1);
    while let Some(a) = args.next() {
        if a == "--ready-json" {
            f.ready_json = true;
        } else if a == "--database-url" {
            let url = args.next().filter(|v| !v.is_empty()).ok_or(CliBootError::MissingDatabaseUrl)?;
            f.database_url = Some(url);
        } else if let Some(url) = a.strip_prefix("--database-url=") {
            if url.is_empty() {
                return Err(CliBootError::EmptyDatabaseUrl);
            }
            f.database_url = Some(url.to_string());
        } else if a == "--storage-url" {
            let url = args.next().filter(|v| !v.is_empty()).ok_or(CliBootError::MissingStorageUrl)?;
            f.storage_url = Some(url);
        } else if let Some(url) = a.strip_prefix("--storage-url=") {
            if url.is_empty() {
                return Err(CliBootError::EmptyStorageUrl);
            }
            f.storage_url = Some(url.to_string());
        } else {
            return Err(CliBootError::UnknownFlag(a));
        }
    }
    Ok(f)
}

fn main() {
    if let Some(raw) = vibevalley_env::env::var_trimmed("VIBEVALLEY_IO_WORKERS") {
        match raw.parse::<usize>() {
            Ok(workers) => v_core::rt::configure_io_workers(workers),
            Err(_) => {
                eprintln!("vibevalley: invalid VIBEVALLEY_IO_WORKERS={raw:?} (expected positive integer)");
                std::process::exit(2);
            }
        }
    }
    let home = vibevalley_server::home::home();
    let verbose = vibevalley_env::env::var_flag("VIBEVALLEY_DEBUG");
    if let Err(why) = vibevalley_server::log::init(home.clone(), verbose) {
        eprintln!("vibevalley: {why}");
        std::process::exit(1);
    }
    v_telemetry::install_panic_hook(home, "vibevalley-server", env!("CARGO_PKG_VERSION"));
    if let Err(why) = run() {
        eprintln!("vibevalley: {why}");
        std::process::exit(1);
    }
}

fn run() -> Result<(), CliBootError> {
    let flags = flags()?;
    let env = vibevalley_env::env::Env::from_process()?;
    let home = vibevalley_server::home::home();
    let port: u16 = env.port.unwrap_or_else(vibevalley_server::home::default_port);
    let mut config = vibevalley_server::Config::try_from_env(home.clone(), env!("CARGO_PKG_VERSION"))?;
    if let Some(database_url) = flags.database_url {
        config.database_url = Some(database_url);
    }
    let storage_config = vibevalley_server::storage::StorageConfig::from_url_override(flags.storage_url.as_deref(), &home).map_err(CliBootError::Storage)?;

    v_core::rt::block_on(async {
        let app = vibevalley_server::app::create_app_with_overrides(config, vibevalley_server::app::Overrides::new().with_storage(storage_config))
            .await
            .map_err(|e| {
                CliBootError::AppStart(match &e.detail {
                    Some(detail) => format!("{e}\n{detail}"),
                    None => e.to_string(),
                })
            })?;
        let addr: std::net::SocketAddr = format!("127.0.0.1:{port}").parse()?;
        let listener = vibevalley_server::gateway::serve(app.server(), addr).map_err(|source| CliBootError::Listen { addr, source })?;
        let url = listener.url();
        app.set_mcp_url(format!("{url}/mcp"));
        let announced = vibevalley_server::home::announce(&home, &url, listener.local_token().unwrap_or("")).map_err(CliBootError::Announce)?;
        eprintln!("vibevalley: listening on {url}");
        if flags.ready_json {
            println!("{}", serde_json::json!({ "url": url, "pid": std::process::id() }));
        }

        use tokio::signal::unix::{SignalKind, signal};
        match (signal(SignalKind::terminate()), signal(SignalKind::interrupt())) {
            (Ok(mut term), Ok(mut int)) => {
                tokio::select! {
                    _ = term.recv() => {}
                    _ = int.recv() => {}
                }
            }
            _ => std::future::pending::<()>().await,
        }

        listener.shutdown().await;
        app.close().await;
        drop(announced);
        Ok(())
    })
}
