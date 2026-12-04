//! `vibevalley-server`: standalone binary entrypoint. `--ready-json` prints
//! `{"url","pid"}` once listening, `--database-url <URL>` overrides the
//! database URL, and `--storage-url <URL>` overrides `VIBEVALLEY_STORAGE_URL`.
//! Remaining configuration reads environment variables via
//! [`vibevalley_server::Config::from_env`].

#[cfg(not(feature = "loom"))]
#[global_allocator]
static GLOBAL: mimalloc::MiMalloc = mimalloc::MiMalloc;

struct Flags {
    ready_json: bool,
    database_url: Option<String>,
    storage_url: Option<String>,
}

fn flags() -> Result<Flags, String> {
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
            let url = args
                .next()
                .filter(|v| !v.is_empty())
                .ok_or_else(|| "--database-url requires a URL".to_string())?;
            f.database_url = Some(url);
        } else if let Some(url) = a.strip_prefix("--database-url=") {
            if url.is_empty() {
                return Err("--database-url requires a non-empty URL".to_string());
            }
            f.database_url = Some(url.to_string());
        } else if a == "--storage-url" {
            let url = args
                .next()
                .filter(|v| !v.is_empty())
                .ok_or_else(|| "--storage-url requires a URL".to_string())?;
            f.storage_url = Some(url);
        } else if let Some(url) = a.strip_prefix("--storage-url=") {
            if url.is_empty() {
                return Err("--storage-url requires a non-empty URL".to_string());
            }
            f.storage_url = Some(url.to_string());
        } else {
            return Err(format!("unknown flag {a}"));
        }
    }
    Ok(f)
}

fn main() {
    if let Some(raw) = vibevalley_env::env::var_trimmed("VIBEVALLEY_IO_WORKERS") {
        match raw.parse::<usize>() {
            Ok(workers) => vibevalley_kit::rt::configure_io_workers(workers),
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
    vibevalley_kit::trace::install_panic_hook(home, "vibevalley-server", env!("CARGO_PKG_VERSION"));
    if let Err(why) = run() {
        eprintln!("vibevalley: {why}");
        std::process::exit(1);
    }
}

fn run() -> Result<(), String> {
    let flags = flags()?;
    let env = vibevalley_env::env::Env::from_process().map_err(|e| e.to_string())?;
    let home = vibevalley_server::home::home();
    let port: u16 = env.port.unwrap_or_else(vibevalley_server::home::default_port);
    let mut config = vibevalley_server::Config::try_from_env(home.clone(), env!("CARGO_PKG_VERSION")).map_err(|e| e.to_string())?;
    if let Some(database_url) = flags.database_url {
        config.database_url = Some(database_url);
    }
    let storage_config =
        vibevalley_server::storage::StorageConfig::from_url_override(flags.storage_url.as_deref(), &home).map_err(|e| format!("the storage: {e}"))?;

    vibevalley_kit::rt::block_on(async {
        let app = vibevalley_server::app::create_app_with_overrides(config, vibevalley_server::app::Overrides::new().with_storage(storage_config))
            .await
            .map_err(|e| match &e.detail {
                Some(detail) => format!("{e}\n{detail}"),
                None => e.to_string(),
            })?;
        let addr = format!("127.0.0.1:{port}").parse().map_err(|e| format!("{e}"))?;
        let listener = vibevalley_server::gateway::serve(app.server(), addr).map_err(|e| format!("listening on {addr}: {e}"))?;
        let url = listener.url();
        app.set_mcp_url(format!("{url}/mcp"));
        let announced = vibevalley_server::home::announce(&home, &url, listener.local_token().unwrap_or("")).map_err(|e| format!("server.json: {e}"))?;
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
