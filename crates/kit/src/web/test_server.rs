use std::net::SocketAddr;

use axum::Router;
use tokio::net::TcpListener;
use tokio::task::JoinHandle;
use tokio_util::sync::CancellationToken;

use super::serve_graceful;

/// Ephemeral loopback HTTP server (`127.0.0.1:0`) for integration tests; cancels cleanly on [`Drop`].
pub struct TestServer {
    addr: SocketAddr,
    shutdown: CancellationToken,
    task: Option<JoinHandle<()>>,
}

impl TestServer {
    /// Binds an ephemeral loopback port and serves `router` on the current Tokio runtime.
    pub async fn spawn(router: Router) -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind loopback TestServer");
        let addr = listener.local_addr().expect("TestServer local_addr");
        let shutdown = CancellationToken::new();
        let token = shutdown.clone();
        let task = tokio::spawn(async move {
            let _ = serve_graceful(listener, router, token).await;
        });
        Self {
            addr,
            shutdown,
            task: Some(task),
        }
    }

    pub fn addr(&self) -> SocketAddr {
        self.addr
    }

    pub fn url(&self) -> String {
        format!("http://{}", self.addr)
    }

    pub fn url_for(&self, path: &str) -> String {
        let suffix = path.strip_prefix('/').unwrap_or(path);
        format!("http://{}/{suffix}", self.addr)
    }

    pub async fn shutdown(mut self) {
        self.shutdown.cancel();
        if let Some(task) = self.task.take() {
            let _ = task.await;
        }
    }
}

impl Drop for TestServer {
    fn drop(&mut self) {
        self.shutdown.cancel();
    }
}

#[cfg(all(test, feature = "net-client"))]
mod tests {
    use super::*;
    use crate::http::loopback_client;
    use crate::web::routing::get;

    #[tokio::test]
    async fn test_server_serves_loopback_and_shuts_down_cleanly() {
        let router = Router::new().route("/ping", get(|| async { "pong" }));
        let server = TestServer::spawn(router).await;
        let resp = loopback_client().get(server.url_for("/ping")).send().await.unwrap();
        assert_eq!(resp.status(), 200);
        assert_eq!(resp.text_bounded(64).await.unwrap(), "pong");
        server.shutdown().await;
    }
}
