//! QQ's bot API: the user gives the bot's AppID and secret, pairs by a
//! message, and the bot hears direct (C2C) messages over the gateway's
//! WebSocket; replies are passive, each to a message of the user's.

use std::num::NonZeroUsize;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use serde_json::json;
use vibevalley_i18n::t;
use vibevalley_kit::cache::LruCache;
use vibevalley_kit::sync::Mutex;
use vibevalley_kit::ws::WsFrame;
use vibevalley_protocol::{ConnectorID, ConnectorLogin};

use super::adapter::{Adapter, AppFailed, ConnectorHttp, FailedKind, Inbound, Linked, LoginIo, Receiving, TokenCache, WsStep, timed, ws_heartbeat_loop};
use vibevalley_protocol::Secret;

pub const API: &str = "https://api.sgroup.qq.com";
pub const TOKEN_URL: &str = "https://bots.qq.com/app/getAppAccessToken";
const INTENTS: u32 = 1 << 25;
/// QQ takes passive replies to a message for minutes only: the counts of the latest messages answered are enough.
const REPLIES_KEPT: usize = 256;

#[derive(Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Keys {
    app_id: String,
    secret: Secret,
}

/// A number QQ sends as a number or as text.
#[derive(Deserialize)]
#[serde(untagged)]
enum Seconds {
    Number(f64),
    Text(String),
}

// A refused AppID or secret answers without a token, with QQ's reason in message: that reason is what the user sees.
#[derive(Deserialize)]
struct TokenAnswer {
    access_token: Option<String>,
    expires_in: Option<Seconds>,
    message: Option<String>,
}

#[derive(Deserialize)]
struct GatewayAnswer {
    url: String,
}

#[derive(Deserialize)]
struct SendAnswer {
    id: Option<String>,
    message: Option<String>,
    code: Option<i64>,
}

#[derive(Deserialize)]
struct Frame {
    op: i64,
    // Frames that are not dispatches may carry s and t as null.
    s: Option<i64>,
    t: Option<String>,
    #[serde(default)]
    d: serde_json::Value,
}

#[derive(Deserialize)]
struct Hello {
    heartbeat_interval: Option<u64>,
}

#[derive(Deserialize)]
struct Author {
    user_openid: Option<String>,
}

/// A C2C message as the gateway dispatches it; fields it leaves out read as none.
#[derive(Deserialize)]
struct C2c {
    id: Option<String>,
    content: Option<String>,
    author: Option<Author>,
    #[serde(default)]
    attachments: Vec<serde::de::IgnoredAny>,
}

#[derive(Debug, PartialEq)]
enum Event {
    Hello { heartbeat: Duration },
    Message(Inbound),
    Reconnect,
    Invalid,
    Other,
}

/// One gateway frame: its sequence number and what it asks of the listener. None when it is not the gateway's JSON.
fn decode(raw: &str) -> Option<(Option<i64>, Event)> {
    let frame: Frame = serde_json::from_str(raw).ok()?;
    let event = match frame.op {
        10 => {
            let asked = serde_json::from_value::<Hello>(frame.d)
                .ok()
                .and_then(|h| h.heartbeat_interval)
                .filter(|ms| *ms > 0);
            Event::Hello {
                heartbeat: Duration::from_millis(asked.unwrap_or(30_000)),
            }
        }
        0 if frame.t.as_deref() == Some("C2C_MESSAGE_CREATE") => match serde_json::from_value::<C2c>(frame.d).ok().and_then(message_of) {
            Some(m) => Event::Message(m),
            None => Event::Other,
        },
        7 => Event::Reconnect,
        9 => Event::Invalid,
        _ => Event::Other,
    };
    Some((frame.s, event))
}

fn message_of(m: C2c) -> Option<Inbound> {
    let id = m.id.filter(|x| !x.is_empty())?;
    let from = m.author?.user_openid.filter(|x| !x.is_empty())?;
    let content = m.content.unwrap_or_default();
    let attached = if m.attachments.is_empty() {
        String::new()
    } else {
        t("server.connector.media.attachment", &[])
    };
    let parts: Vec<&str> = [content.trim(), attached.as_str()].into_iter().filter(|p| !p.is_empty()).collect();
    Some(Inbound {
        text: parts.join("\n"),
        reply: id.clone(),
        id,
        from,
        quoted: String::new(),
    })
}

/// The next msg_seq for a reply to `msg`: QQ refuses the same (msg_id, msg_seq) twice.
fn next_reply_seq(seqs: &mut LruCache<String, u32>, msg: &str) -> u32 {
    let next = seqs.get(msg).copied().unwrap_or(0) + 1;
    seqs.insert(msg.to_owned(), next);
    next
}

pub struct Qq {
    api: String,
    token_at: String,
    /// One active QQ account; changing its credentials evicts the previous token.
    token: TokenCache,
    reply_seq: Mutex<LruCache<String, u32>>,
}

impl Qq {
    pub fn new(api: String, token_at: String) -> Qq {
        Qq {
            api,
            token_at,
            token: TokenCache::default(),
            reply_seq: Mutex::new(LruCache::new(NonZeroUsize::new(REPLIES_KEPT).expect("non-zero"))),
        }
    }

    async fn token(&self, keys: &Keys) -> Result<String, AppFailed> {
        let of = format!("{}\u{0}{}", keys.app_id, keys.secret.expose());
        if let Some(cached) = self.token.get(&of) {
            return Ok(cached);
        }
        let auth = |why: String| AppFailed::failed(t("server.connector.qq.auth", &[("why", why.into())]));
        let body: TokenAnswer = timed(
            Duration::from_secs(20),
            || AppFailed::failed(t("server.connector.qq.authTimeout", &[])),
            ConnectorHttp::post_json(
                &self.token_at,
                &json!({ "appId": keys.app_id, "clientSecret": keys.secret.expose() }),
                &[],
                auth,
            ),
        )
        .await?;
        let Some(token) = body.access_token.filter(|x| !x.is_empty()) else {
            return Err(auth(
                body.message.filter(|m| !m.is_empty()).unwrap_or_else(|| t("server.connector.qq.badKeys", &[])),
            ));
        };
        let seconds = match body.expires_in {
            Some(Seconds::Number(n)) => n as i64,
            Some(Seconds::Text(s)) => s.trim().parse().unwrap_or(7200),
            None => 7200,
        };
        self.token.put(of, token.clone(), seconds);
        Ok(token)
    }

    fn auth_headers<'a>(keys: &'a Keys, auth_val: &'a str) -> [(&'static str, &'a str); 2] {
        [("Authorization", auth_val), ("X-Union-Appid", &keys.app_id)]
    }

    /// Until the gateway closes or fails, taking each message before the next is read.
    async fn listen(&self, keys: &Keys, io: &Receiving<'_>) -> AppFailed {
        let token = match self.token(keys).await {
            Ok(t) => t,
            Err(e) => return e,
        };
        let auth_val = format!("QQBot {token}");
        let gateway_failed = |why: String| AppFailed::failed(t("server.connector.qq.gateway", &[("why", why.into())]));
        let gateway: GatewayAnswer = match ConnectorHttp::get_json(format!("{}/gateway", self.api), &Self::auth_headers(keys, &auth_val), gateway_failed).await
        {
            Ok(g) => g,
            Err(e) => return e,
        };
        if gateway.url.is_empty() {
            return AppFailed::failed(t("server.connector.qq.noGateway", &[]));
        }
        let broken = || AppFailed::failed(t("server.connector.qq.gatewayError", &[]));
        ws_heartbeat_loop(
            gateway.url.as_str(),
            io,
            None,
            None::<i64>,
            |_| broken(),
            |seq| WsFrame::Text(json!({ "op": 1, "d": seq }).to_string()),
            |frame, seq| {
                let raw = match frame {
                    WsFrame::Text(raw) => raw,
                    WsFrame::Close(close) => {
                        let code = close.map_or(1005, |c| c.code);
                        return Err(AppFailed::failed(t("server.connector.qq.closed", &[("code", i64::from(code).into())])));
                    }
                    _ => return Ok(WsStep::default()),
                };
                let (s, event) = decode(raw.as_str()).ok_or_else(broken)?;
                *seq = s.or(*seq);
                match event {
                    Event::Hello { heartbeat } => Ok(WsStep {
                        inbound: None,
                        reply: Some(WsFrame::Text(
                            json!({ "op": 2, "d": { "token": &auth_val, "intents": INTENTS, "shard": [0, 1], "properties": {} } }).to_string(),
                        )),
                        start_heartbeat: Some(heartbeat),
                    }),
                    Event::Message(m) => Ok(WsStep {
                        inbound: Some(m),
                        ..WsStep::default()
                    }),
                    Event::Reconnect => Err(AppFailed::failed(t("server.connector.qq.reconnect", &[]))),
                    Event::Invalid => Err(AppFailed::failed(t("server.connector.qq.invalid", &[]))),
                    Event::Other => Ok(WsStep::default()),
                }
            },
        )
        .await
    }
}

/// A refused send, by its status: a bad login is stale; a passive reply refused (too late, too many) waits for the
/// user's next message.
fn send_failure(status: u16, message: String) -> AppFailed {
    let kind = match status {
        401 => FailedKind::Stale,
        400..=499 => FailedKind::Restricted,
        _ => FailedKind::Failed,
    };
    AppFailed::new(kind, message)
}

impl Adapter for Qq {
    type Keys = Keys;
    const ID: ConnectorID = ConnectorID::Qq;
    const MAX_CHARS: usize = 2000;

    async fn login(&self, input: &ConnectorLogin, _io: &LoginIo<'_>) -> Result<Linked<Keys>, AppFailed> {
        let given = |x: &Option<String>| x.as_deref().unwrap_or("").trim().to_string();
        let keys = Keys {
            app_id: given(&input.app_id),
            secret: Secret::new(given(&input.secret)),
        };
        if keys.app_id.is_empty() || keys.secret.is_empty() {
            return Err(AppFailed::failed(t("server.connector.qqKeys", &[])));
        }
        self.token(&keys).await?;
        Ok(Linked { keys, user: String::new() })
    }

    async fn receive(&self, keys: &Keys, io: &Receiving<'_>) -> AppFailed {
        self.listen(keys, io).await
    }

    async fn send(&self, keys: &Keys, to: &str, text: &str, reply: &str) -> Result<String, AppFailed> {
        let token = self.token(keys).await.map_err(|e| send_failure(401, e.message))?;
        let mut payload = json!({ "content": text, "msg_type": 0 });
        if !reply.is_empty() {
            payload["msg_id"] = json!(reply);
            payload["msg_seq"] = json!(next_reply_seq(&mut self.reply_seq.lock(), reply));
        }
        let failed = |why: String| AppFailed::failed(t("server.connector.qq.send", &[("why", why.into())]));
        let mut url = url::Url::parse(&self.api).map_err(|e| failed(e.to_string()))?;
        url.path_segments_mut()
            .map_err(|()| failed("no path".into()))?
            .pop_if_empty()
            .extend(["v2", "users", to, "messages"]);
        let req = vibevalley_kit::http::client()
            .post(url.as_str())
            .header("Authorization", format!("QQBot {token}"))
            .header("X-Union-Appid", &keys.app_id)
            .json(&payload);
        let (status, is_ok, bytes) = timed(Duration::from_secs(25), || failed("timed out".into()), ConnectorHttp::send_bytes(req, failed)).await?;
        let read = serde_json::from_slice::<SendAnswer>(&bytes);
        if !is_ok {
            let code = read.as_ref().ok().and_then(|r| r.code).unwrap_or(i64::from(status));
            let message = read.ok().and_then(|r| r.message).unwrap_or_default();
            return Err(send_failure(status, failed(format!("{code} {message}").trim().to_string()).message));
        }
        let read = read.map_err(|e| AppFailed::failed(t("server.connector.qq.unread", &[("why", e.to_string().into())])))?;
        match read.id.filter(|id| !id.is_empty()) {
            Some(id) if read.code.unwrap_or(0) == 0 => Ok(id),
            _ => Err(AppFailed::failed(t(
                "server.connector.qq.noId",
                &[("why", read.message.unwrap_or_default().into())],
            ))),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_gateway_event_is_decoded_and_wrong_field_types_are_refused() {
        vibevalley_i18n::set_locale("zh");
        let dispatch = r#"{"op":0,"s":7,"t":"C2C_MESSAGE_CREATE","d":{"id":"m1","content":" 你好 ","author":{"user_openid":"u1"},"attachments":[{}]}}"#;
        assert_eq!(
            decode(dispatch),
            Some((
                Some(7),
                Event::Message(Inbound {
                    id: "m1".into(),
                    from: "u1".into(),
                    text: "你好\n[附件]".into(),
                    reply: "m1".into(),
                    quoted: String::new(),
                })
            ))
        );
        assert_eq!(decode("null"), None);
        assert_eq!(decode(r#"{"op":"0"}"#), None);
        assert_eq!(decode(r#"{"op":0,"s":"7"}"#), None);
        assert_eq!(
            decode(r#"{"op":0,"s":1,"t":"C2C_MESSAGE_CREATE","d":{"id":"m2"}}"#),
            Some((Some(1), Event::Other))
        );
    }

    #[test]
    fn a_frame_that_is_not_a_dispatch_may_carry_s_and_t_as_null() {
        assert_eq!(
            decode(r#"{"op":10,"s":null,"t":null,"d":{"heartbeat_interval":41250}}"#),
            Some((
                None,
                Event::Hello {
                    heartbeat: Duration::from_millis(41_250)
                }
            ))
        );
        assert_eq!(decode(r#"{"op":11,"s":null,"t":null}"#), Some((None, Event::Other)));
        assert_eq!(decode(r#"{"op":7}"#), Some((None, Event::Reconnect)));
        assert_eq!(decode(r#"{"op":9,"d":false}"#), Some((None, Event::Invalid)));
    }

    #[test]
    fn reply_numbers_count_each_message_and_keep_only_the_latest_messages() {
        let mut seqs = LruCache::new(NonZeroUsize::new(REPLIES_KEPT).unwrap());
        assert_eq!(next_reply_seq(&mut seqs, "a"), 1);
        assert_eq!(next_reply_seq(&mut seqs, "a"), 2);
        assert_eq!(next_reply_seq(&mut seqs, "b"), 1);
        for i in 0..REPLIES_KEPT {
            next_reply_seq(&mut seqs, &format!("m{i}"));
        }
        assert_eq!(seqs.len(), REPLIES_KEPT);
        // "a" and "b" went past the cap: answered again, they count from one.
        assert_eq!(next_reply_seq(&mut seqs, "a"), 1);
        assert_eq!(next_reply_seq(&mut seqs, "m255"), 2);
    }
}
