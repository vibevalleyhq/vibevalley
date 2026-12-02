//! Blocking HTTP client facade (`net-client-blocking`) for synchronous integration tests.

use std::time::Duration;

use serde::Serialize;
use serde::de::DeserializeOwned;

use super::client::{HttpError, Method, install_tls};
use crate::core::secret::global_redactor;

fn scrub(raw: String) -> String {
    let mut count = 0;
    global_redactor().redact_owned(raw, &mut count)
}

/// Returns a loopback blocking [`Client`] bypassing system HTTP proxies (`no_proxy`).
pub fn loopback_client() -> Client {
    Client::builder().no_proxy().build().expect("kit::http::blocking::loopback_client")
}

/// Fluent builder for blocking [`Client`].
pub struct ClientBuilder {
    inner: reqwest::blocking::ClientBuilder,
}

impl ClientBuilder {
    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.inner = self.inner.timeout(timeout);
        self
    }

    pub fn connect_timeout(mut self, timeout: Duration) -> Self {
        self.inner = self.inner.connect_timeout(timeout);
        self
    }

    pub fn no_proxy(mut self) -> Self {
        self.inner = self.inner.no_proxy();
        self
    }

    pub fn redirect_none(mut self) -> Self {
        self.inner = self.inner.redirect(reqwest::redirect::Policy::none());
        self
    }

    pub fn build(self) -> Result<Client, HttpError> {
        self.inner.build().map(|inner| Client { inner }).map_err(HttpError::from_reqwest)
    }
}

/// Synchronous HTTP client hiding `reqwest::blocking`.
#[derive(Clone, Debug)]
pub struct Client {
    inner: reqwest::blocking::Client,
}

impl Client {
    pub fn builder() -> ClientBuilder {
        install_tls();
        ClientBuilder {
            inner: reqwest::blocking::Client::builder(),
        }
    }

    pub fn request(&self, method: Method, url: impl AsRef<str>) -> RequestBuilder {
        let m = match method {
            Method::Get => reqwest::Method::GET,
            Method::Post => reqwest::Method::POST,
            Method::Put => reqwest::Method::PUT,
            Method::Patch => reqwest::Method::PATCH,
            Method::Delete => reqwest::Method::DELETE,
            Method::Head => reqwest::Method::HEAD,
        };
        RequestBuilder {
            inner: self.inner.request(m, url.as_ref()),
        }
    }

    pub fn get(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Get, url)
    }

    pub fn post(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Post, url)
    }

    pub fn put(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Put, url)
    }

    pub fn patch(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Patch, url)
    }

    pub fn delete(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Delete, url)
    }

    pub fn head(&self, url: impl AsRef<str>) -> RequestBuilder {
        self.request(Method::Head, url)
    }
}

pub struct RequestBuilder {
    inner: reqwest::blocking::RequestBuilder,
}

impl RequestBuilder {
    pub fn header(mut self, name: impl AsRef<str>, value: impl AsRef<str>) -> Self {
        self.inner = self.inner.header(name.as_ref(), value.as_ref());
        self
    }

    pub fn bearer_auth(mut self, token: impl std::fmt::Display) -> Self {
        self.inner = self.inner.bearer_auth(token);
        self
    }

    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.inner = self.inner.timeout(timeout);
        self
    }

    pub fn json<T: Serialize + ?Sized>(mut self, value: &T) -> Self {
        self.inner = self.inner.json(value);
        self
    }

    pub fn body(mut self, body: impl Into<reqwest::blocking::Body>) -> Self {
        self.inner = self.inner.body(body);
        self
    }

    pub fn send(self) -> Result<Response, HttpError> {
        self.inner.send().map(|inner| Response { inner }).map_err(HttpError::from_reqwest)
    }
}

pub struct Response {
    inner: reqwest::blocking::Response,
}

impl Response {
    pub fn status(&self) -> u16 {
        self.inner.status().as_u16()
    }

    pub fn is_success(&self) -> bool {
        self.inner.status().is_success()
    }

    pub fn header(&self, name: &str) -> Option<&str> {
        self.inner.headers().get(name).and_then(|v| v.to_str().ok())
    }

    pub fn headers(&self) -> &reqwest::header::HeaderMap {
        self.inner.headers()
    }

    pub fn text(self) -> Result<String, HttpError> {
        self.inner.text().map_err(HttpError::from_reqwest)
    }

    pub fn bytes(self) -> Result<Vec<u8>, HttpError> {
        self.inner.bytes().map(|b| b.to_vec()).map_err(HttpError::from_reqwest)
    }

    pub fn json<T: DeserializeOwned>(self) -> Result<T, HttpError> {
        let bytes = self.bytes()?;
        serde_json::from_slice(&bytes).map_err(|e| HttpError::Decode(scrub(e.to_string())))
    }
}

impl std::io::Read for Response {
    fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
        std::io::Read::read(&mut self.inner, buf)
    }
}
