use vibevalley_core::SliceMask;
use vibevalley_i18n::{list, t};
use vibevalley_protocol::{
    ApiError, Attachment, BizCode, CallState, ChatMessage, MessageHit, MessageKind, NoteCard, NoticeLevel, ParticipantId, Preview, SubjectKind,
};

use super::model::{Q, WriteTx, message_of};
use super::service::Chat;
use super::types::{
    AddressedMessage, ChannelEvent, HELD_SHOWN, LAST_MAX, Made, Meta, NO_NUMBER, Note, Noticing, Picked, Posting, RETRY_WINDOW_MS, SEARCH_MAX, SEND_KEY_MAX,
    Saying, Speaking, Spoken, ThreadSubject, Write, line_of, local_user_id, meta_of, meta_text, no_channel, reactions_of, reactions_text, refused, to_message,
};
use super::words::{self, Has};
use crate::context::{LookIn, missing, now};
use crate::service::channel::{MsgRow, SearchParams};

impl Chat {
    async fn attachments_of(&self, ids: &[String]) -> Result<Vec<Attachment>, ApiError> {
        let mut out: Vec<Attachment> = Vec::new();
        for id in ids {
            if out.iter().any(|a| &a.id == id) {
                continue;
            }
            let found = self
                .ctx
                .service
                .storage
                .find_attachment(id)
                .await
                .q()?
                .ok_or_else(|| ApiError::new(BizCode::NotFound, t("server.attachment.noAttachment", &[("id", id.as_str().into())])))?;
            out.push(found);
        }
        Ok(out)
    }

    /// `say`: the user's words in a place; the farm goes live.
    pub async fn say_async(&self, s: Saying) -> Result<(ChatMessage, bool), ApiError> {
        if self.ctx.live.set_call(CallState::Live, String::new()) {
            self.ctx.mark_dirty(SliceMask::INBOX);
        }
        let command = s.command.filter(|c| !c.name.trim().is_empty()).map(|c| vibevalley_protocol::ChannelCommand {
            name: c.name.trim().to_string(),
            args: c.args.trim().to_string(),
        });
        let files = self.attachments_of(&s.attachments).await?;
        if s.text.trim().is_empty() && files.is_empty() && command.is_none() {
            return Err(refused(t("server.channel.empty", &[])));
        }
        if s.send_key.encode_utf16().count() > SEND_KEY_MAX {
            return Err(refused(t("server.channel.sendKeyLong", &[])));
        }
        let sender = s.from.clone().unwrap_or_else(ParticipantId::local_user);
        if !sender.is_human() {
            return Err(refused(t("server.channel.notYours", &[])));
        }
        let sender_id = sender.to_string();
        let written = {
            let mut inner = self.locked().await;
            if inner.model.participant(&sender_id).is_none() {
                let mut wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
                wtx.ensure_human(&sender, s.from_name.as_deref()).await?;
                wtx.commit().await?;
            }
            if let Some(to) = &s.to
                && !inner.model.is_orchestrator_seat(to)
            {
                return Err(refused(t("server.channel.notOrchestrator", &[("id", to.as_str().into())])));
            }
            let mut opened = None;
            let place = match &s.channel {
                None => inner.model.default_id(),
                Some(c) if inner.model.channel(c).is_some() => c.clone(),
                Some(c) => {
                    let (place, thread) = self.resolve_target_async(&mut inner, &sender_id, c).await?;
                    opened = thread;
                    place
                }
            };
            if let Some(thread) = opened {
                self.publish_channel_async(&inner.model, &thread).await?;
            }
            if inner.model.channel(&place).is_none() {
                return Err(no_channel(&place));
            }
            self.answered_async(&place, s.reply_to).await?;
            let picked = Picked {
                agent: s.picked.as_ref().and_then(|p| p.agent.clone()).filter(|a| !a.is_empty()),
                repo: s
                    .picked
                    .as_ref()
                    .and_then(|p| p.repo.as_deref())
                    .map(str::trim)
                    .filter(|r| !r.is_empty())
                    .map(str::to_string),
            };
            let voice = s.source.as_deref() == Some("voice");
            let meta = Meta {
                ingress_recipient: s.to.clone(),
                attachments: (!files.is_empty()).then_some(files),
                picked: (picked.agent.is_some() || picked.repo.is_some()).then_some(picked),
                view_context: s.view_context.clone(),
                ingress_source: s.source.clone(),
                spoken: voice.then_some(true),
                response_port: s.response_port.clone(),
                voice_mode: s.voice_mode.clone(),
                command: command.clone(),
                ..Meta::default()
            };
            let body_text = if s.text.trim().is_empty() {
                command
                    .as_ref()
                    .map(|c| {
                        if c.args.is_empty() {
                            format!("/{}", c.name)
                        } else {
                            format!("/{} {}", c.name, c.args)
                        }
                    })
                    .unwrap_or_default()
            } else {
                s.text.trim().to_string()
            };
            let empty = meta == Meta::default();
            let written = self
                .write_async(
                    &mut inner,
                    Write {
                        send_key: Some(s.send_key.clone()),
                        read_by: Some(sender_id.clone()),
                        reply_to: s.reply_to,
                        meta: (!empty).then_some(meta),
                        ..Write::new(&place, &sender_id, MessageKind::Chat, &body_text)
                    },
                )
                .await?;
            if !written.again && !written.absent.is_empty() {
                let who: Vec<String> = written.absent.iter().map(|m| words::mention_of(m).unwrap_or_else(|| format!("@{m}"))).collect();
                self.ctx.live.publish_notice(
                    now(),
                    NoticeLevel::Warn,
                    t("server.channel.absent", &[("who", list(&who).into()), ("n", written.absent.len().into())]),
                );
            }
            written
        };
        Ok((to_message(&written.row), written.again))
    }

    /// Convenience helper matching prior `ChannelAnnouncePort::say_in_async`.
    pub async fn say_in_async(&self, channel: &str, text: &str, send_key: String) -> Result<ChatMessage, ApiError> {
        self.say_async(Saying {
            text: text.to_string(),
            channel: Some(channel.to_string()),
            send_key,
            ..Saying::default()
        })
        .await
        .map(|(m, _)| m)
    }

    /// `speak`: an agent's words. A retry of the same words is the same
    /// message; newer words it has not seen are shown instead (held); a
    /// channel right after reading a thread elsewhere is confirmed once.
    pub async fn speak_async(&self, s: Speaking) -> Result<Spoken, ApiError> {
        self.prepare_seat(&s.from);
        let mut inner = self.locked().await;
        let text = s.text.trim();
        if text.is_empty() {
            return Err(refused(t("server.channel.empty", &[])));
        }
        let (channel, opened) = self.resolve_target_async(&mut inner, &s.from, s.target.as_deref().unwrap_or("")).await?;
        if let Some(thread) = opened {
            self.publish_channel_async(&inner.model, &thread).await?;
        }
        let row = inner
            .model
            .channel(&channel)
            .cloned()
            .ok_or_else(|| refused(t("server.channel.channelGone", &[])))?;
        let target = inner.model.target_of_channel(&row);
        {
            let channels = &self.ctx.service.channel;
            if let Some(again) = channels.recent_duplicate(&s.from, &channel, text, now() - RETRY_WINDOW_MS).await.q()?
                && let Some(m) = channels.message_by_id(&again).await.q()?
            {
                return Ok(Spoken::Sent {
                    message: Box::new(to_message(&m)),
                    target,
                    absent: vec![],
                });
            }
        }
        let last = inner.model.last_read.get(&s.from).cloned().unwrap_or_default();
        if row.r#type != "thread" && !s.confirm && !last.is_empty() && last != target {
            return Ok(Spoken::Confirm { target, last_read: last });
        }
        let unseen = self.ctx.service.channel.unseen_in(&channel, &s.from).await.q()?;
        if !unseen.is_empty() && !s.anyway {
            let mut shown = vec![];
            {
                let channels = &self.ctx.service.channel;
                for id in unseen.iter().take(HELD_SHOWN) {
                    if let Some(m) = channels.message_by_id(id).await.q()? {
                        shown.push(inner.model.addressed_of(&m, &self.storage));
                    }
                }
            }
            if let Some(newest) = shown.last() {
                let n = newest.number;
                let mut wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
                wtx.set_read(&s.from, &channel, n, now()).await?;
                wtx.commit().await?;
            }
            let more = unseen.len() - shown.len();
            return Ok(Spoken::Held { target, shown, more });
        }
        self.answered_async(&channel, s.reply).await?;
        let written = self
            .write_async(
                &mut inner,
                Write {
                    reply_to: s.reply,
                    meta: Some(Meta {
                        run: s.run.clone(),
                        ..Meta::default()
                    }),
                    ..Write::new(&channel, &s.from, MessageKind::Chat, text)
                },
            )
            .await?;
        let n = written.row.number;
        {
            let mut wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            wtx.set_read(&s.from, &channel, n, now()).await?;
            wtx.commit().await?;
        }
        Ok(Spoken::Sent {
            message: Box::new(to_message(&written.row)),
            target,
            absent: written.absent,
        })
    }

    /// `post`: words written as `from` into a place; the speaker has read
    /// the place up to them.
    pub async fn post_async(&self, p: Posting) -> Result<(ChatMessage, bool), ApiError> {
        let written = {
            let mut inner = self.locked().await;
            if p.send_key.encode_utf16().count() > SEND_KEY_MAX {
                return Err(refused(t("server.channel.sendKeyLong", &[])));
            }
            if p.text.trim().is_empty() && p.made.is_none() {
                return Err(refused(t("server.channel.empty", &[])));
            }
            let place = if inner.model.channel(&p.channel).is_some() {
                p.channel.clone()
            } else {
                let (place, opened) = self.resolve_target_async(&mut inner, &p.from, &p.channel).await?;
                if let Some(thread) = opened {
                    self.publish_channel_async(&inner.model, &thread).await?;
                }
                place
            };
            if inner.model.channel(&place).is_none() {
                return Err(refused(t("server.channel.channelGone", &[])));
            }
            let mut meta = Meta {
                run: p.run.clone(),
                spoken: p.spoken.then_some(true),
                ..Meta::default()
            };
            match &p.made {
                Some(Made::Card(card)) => meta.note = Some(card.clone()),
                Some(Made::Attachments(ids)) => meta.attachments = Some(self.attachments_of(ids).await?),
                None => {}
            }
            self.write_async(
                &mut inner,
                Write {
                    meta: Some(meta),
                    send_key: Some(p.send_key.clone()),
                    read_by: Some(p.from.clone()),
                    ..Write::new(&place, &p.from, MessageKind::Chat, p.text.trim())
                },
            )
            .await?
        };
        Ok((to_message(&written.row), written.again))
    }

    /// Posts a note announcement card into `channel`.
    pub async fn post_card_async(
        &self,
        from: &str,
        channel: &str,
        text: &str,
        card: NoteCard,
        run: Option<String>,
        send_key: String,
    ) -> Result<ChatMessage, ApiError> {
        let (msg, _) = self
            .post_async(Posting {
                from: from.to_string(),
                channel: channel.to_string(),
                text: text.to_string(),
                run,
                send_key,
                made: Some(Made::Card(card)),
                spoken: false,
            })
            .await?;
        Ok(msg)
    }

    /// Posts an attachment announcement into `channel`.
    pub async fn post_attachments_async(
        &self,
        from: &str,
        channel: &str,
        text: &str,
        attachments: Vec<String>,
        send_key: String,
    ) -> Result<ChatMessage, ApiError> {
        let (msg, _) = self
            .post_async(Posting {
                from: from.to_string(),
                channel: channel.to_string(),
                text: text.to_string(),
                run: None,
                send_key,
                made: Some(Made::Attachments(attachments)),
                spoken: false,
            })
            .await?;
        Ok(msg)
    }

    /// `notice`: the farm's line; best effort, never fails, wakes no one.
    pub async fn notice_async(&self, n: Noticing) {
        let mut inner = self.locked().await;
        self.notice_locked_async(&mut inner, n).await;
    }

    pub(super) async fn notice_locked_async(&self, inner: &mut super::model::Inner, n: Noticing) {
        if n.until_user_speaks && self.ctx.service.channel.notice_since_user(&n.channel, &n.code).await.unwrap_or(0) > 0 {
            return;
        }
        let w = Write {
            meta: Some(Meta {
                code: Some(n.code),
                ..Meta::default()
            }),
            send_key: Some(n.send_key),
            ..Write::new(&n.channel, "system", MessageKind::Notice, &n.text)
        };
        if let Err(e) = self.write_async(inner, w).await {
            eprintln!("vibevalley-server: chat: notice: {}", e.message);
        }
    }

    /// `note`: a dispatch or report; `topic` opens the place's thread about
    /// it under the note.
    pub async fn note_async(&self, n: Note) -> Result<String, ApiError> {
        self.note_once_async(n, None).await
    }

    pub(crate) async fn note_once_async(&self, n: Note, key: Option<String>) -> Result<String, ApiError> {
        let mut inner = self.locked().await;
        if let Some(seat) = &n.seat {
            let mut wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            wtx.seat(seat).await?;
            wtx.commit().await?;
        }
        let written = self
            .write_async(
                &mut inner,
                Write {
                    meta: Some(n.meta),
                    send_key: key,
                    thread: n.topic,
                    member: n.member,
                    ..Write::new(&n.channel, &n.from, n.kind, &n.text)
                },
            )
            .await?;
        if let Some(mut seat) = n.seat {
            if seat.home.is_none() && !written.thread.is_empty() {
                seat.home = Some(written.thread.clone());
            }
            let at = now();
            let mut wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            wtx.seat(&seat).await?;
            wtx.set_read(&seat.id, &n.channel, written.row.number, at).await?;
            wtx.commit().await?;
        }
        Ok(written.thread)
    }

    /// `edit`: a participant's own words, changed; nobody is woken.
    pub async fn edit_async(&self, id: &str, text: &str, keep: Option<&[String]>) -> Result<ChatMessage, ApiError> {
        self.edit_as_async(&ParticipantId::local_user(), id, text, keep).await
    }

    pub async fn edit_as_async(&self, who: &ParticipantId, id: &str, text: &str, keep: Option<&[String]>) -> Result<ChatMessage, ApiError> {
        let mut inner = self.locked().await;
        let row = message_of(&self.ctx.service.channel, id).await?;
        if row.sender_id != who.to_string() || row.kind != "chat" || row.deleted_at.is_some() {
            return Err(refused(t("server.channel.notYours", &[])));
        }
        let mut meta = meta_of(row.meta.as_deref());
        let had = meta.attachments.clone().unwrap_or_default();
        let files: Vec<Attachment> = match keep {
            None => had.clone(),
            Some(keep) => had.iter().filter(|a| keep.contains(&a.id)).cloned().collect(),
        };
        let words = text.trim().to_string();
        if words.is_empty() && files.is_empty() {
            return Err(refused(t("server.channel.empty", &[])));
        }
        if words == row.body && files.len() == had.len() {
            return Ok(to_message(&row));
        }
        let files_changed = files.len() != had.len();
        meta.attachments = Some(files);
        let text_meta = meta_text(Some(&meta));
        let at = now();
        {
            let wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            let channels = &self.ctx.service.channel;
            let revision = channels.bump_revision_in_tx(&wtx.tx, &row.channel_id).await.q()?;
            channels.edit_message_in_tx(&wtx.tx, id, &words, at, revision).await.q()?;
            if files_changed {
                channels.set_meta_in_tx(&wtx.tx, id, text_meta.as_deref(), revision).await.q()?;
            }
            let parsed_links = vibevalley_core::note::links::extract_markdown_links(&words);
            self.ctx
                .service
                .link
                .replace_parsed_links_in_tx(
                    &wtx.tx,
                    &vibevalley_protocol::EntityRef::Message { id: id.to_owned() },
                    &parsed_links,
                    &who.to_string(),
                    at,
                )
                .await
                .q()?;
            wtx.commit().await?;
        }
        let changed = self.finish_message_change_async(&inner.model, &row).await?;
        self.emit_event(ChannelEvent::Edited(changed.clone()));
        if words != row.body {
            self.embed_later(&MsgRow { body: words.clone(), ..row });
        }
        Ok(changed)
    }

    /// `remove`: its words go, its number stays, pending deliveries are withdrawn immediately.
    pub async fn remove_async(&self, id: &str) -> Result<(), ApiError> {
        let mut inner = self.locked().await;
        let row = message_of(&self.ctx.service.channel, id).await?;
        if row.deleted_at.is_some() {
            return Err(refused(t("server.channel.messageGone", &[])));
        }
        let at = now();
        {
            let wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            let channels = &self.ctx.service.channel;
            let revision = channels.bump_revision_in_tx(&wtx.tx, &row.channel_id).await.q()?;
            channels.delete_message_in_tx(&wtx.tx, id, at, revision).await.q()?;
            channels.delete_mentions_for_message_in_tx(&wtx.tx, id).await.q()?;
            channels.withdraw_deliveries_for_message_in_tx(&wtx.tx, id, at).await.q()?;
            self.ctx
                .service
                .link
                .delete_for_entity_in_tx(&wtx.tx, vibevalley_protocol::EntityKind::Message, id)
                .await
                .q()?;
            wtx.commit().await?;
        }
        let message = self.finish_message_change_async(&inner.model, &row).await?;
        self.publish_user_mentions_async(&inner.model).await?;
        self.emit_event(ChannelEvent::Removed(message));
        Ok(())
    }

    pub async fn preview_remove_async(&self, id: &str) -> Result<Preview, ApiError> {
        let channels = &self.ctx.service.channel;
        let row = message_of(channels, id).await?;
        if row.deleted_at.is_some() {
            return Err(refused(t("server.channel.messageGone", &[])));
        }
        let target = {
            let model = self.model();
            model.channel(&row.channel_id).map(|c| model.target_of_channel(c)).unwrap_or_default()
        };
        let mut does = vec![t(
            "server.channel.deletes",
            &[
                ("target", target.into()),
                ("number", row.number.into()),
                ("name", row.sender_name.as_str().into()),
                ("text", line_of(&row.body, LAST_MAX).into()),
            ],
        )];
        let pending = channels.pending_deliveries_for_message(id).await.q()?;
        if pending > 0 {
            does.push(t("server.channel.deletesDeliveries", &[("n", pending.into())]));
        }
        Ok(Preview { does })
    }

    /// `reacting`: setting a reaction as it already is writes nothing.
    pub async fn react_async(&self, id: &str, who: &str, emoji: &str, on: bool) -> Result<ChatMessage, ApiError> {
        let mut inner = self.locked().await;
        let e = emoji.trim();
        let fits = !e.is_empty() && e.chars().count() <= 16 && !e.chars().any(char::is_whitespace);
        if !fits {
            return Err(refused(t("server.channel.badEmoji", &[])));
        }
        let row = message_of(&self.ctx.service.channel, id).await?;
        if row.deleted_at.is_some() {
            return Err(refused(t("server.channel.messageGone", &[])));
        }
        let mut r = reactions_of(row.reactions.as_deref());
        let at = r.iter().position(|(k, _)| k == e);
        let by = at.map(|i| r[i].1.clone()).unwrap_or_default();
        if by.iter().any(|b| b == who) == on {
            return Ok(to_message(&row));
        }
        let next: Vec<String> = if on {
            by.into_iter().chain([who.to_string()]).collect()
        } else {
            by.into_iter().filter(|b| b != who).collect()
        };
        match at {
            Some(i) => r[i].1 = next,
            None => r.push((e.to_string(), next)),
        }
        let text = reactions_text(&r);
        {
            let wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            let channels = &self.ctx.service.channel;
            let revision = channels.bump_revision_in_tx(&wtx.tx, &row.channel_id).await.q()?;
            channels.set_reactions_in_tx(&wtx.tx, id, text.as_deref(), revision).await.q()?;
            wtx.commit().await?;
        }
        let message = self.finish_message_change_async(&inner.model, &row).await?;
        self.emit_event(ChannelEvent::Reacted(message.clone()));
        Ok(message)
    }

    pub async fn pin_async(&self, id: &str, on: bool) -> Result<ChatMessage, ApiError> {
        let mut inner = self.locked().await;
        let row = message_of(&self.ctx.service.channel, id).await?;
        if row.deleted_at.is_some() {
            return Err(refused(t("server.channel.messageGone", &[])));
        }
        if row.pinned_at.is_some() == on {
            return Ok(to_message(&row));
        }
        let at = now();
        {
            let wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            let channels = &self.ctx.service.channel;
            let revision = channels.bump_revision_in_tx(&wtx.tx, &row.channel_id).await.q()?;
            channels.set_pinned_in_tx(&wtx.tx, id, on.then_some(at), revision).await.q()?;
            wtx.commit().await?;
        }
        let message = self.finish_message_change_async(&inner.model, &row).await?;
        self.emit_event(ChannelEvent::Pinned(message.clone()));
        Ok(message)
    }

    pub async fn pins_async(&self, channel: &str) -> Result<Vec<ChatMessage>, ApiError> {
        if self.model().channel(channel).is_none() {
            return Err(no_channel(channel));
        }
        Ok(self.ctx.service.channel.pinned_in(channel).await.q()?.iter().map(to_message).collect())
    }

    /// `create_thread_async`: idempotent wrapper over [`Self::thread_under_async`] using
    /// the domain's internal `thread_keys` gate.
    pub async fn create_thread_async(&self, id: &str, request_key: Option<&str>) -> Result<String, ApiError> {
        self.thread_keys.once(request_key, self.thread_under_async(id)).await
    }

    /// `thread_under_async`: the thread under a message in a channel, made if
    /// there is none.
    pub async fn thread_under_async(&self, id: &str) -> Result<String, ApiError> {
        let mut inner = self.locked().await;
        let row = message_of(&self.ctx.service.channel, id).await?;
        if inner.model.channel(&row.channel_id).is_none_or(|c| c.r#type != "channel") {
            return Err(refused(t("server.channel.threadOnlyInChannel", &[])));
        }
        let talk = ThreadSubject {
            kind: SubjectKind::Talk,
            id: String::new(),
            owner: String::new(),
        };
        let thread = {
            let mut wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            let thread = wtx.thread_for(&row.id, row.number, &row.channel_id, &talk).await?;
            wtx.commit().await?;
            thread
        };
        self.publish_channel_async(&inner.model, &thread).await?;
        Ok(thread)
    }

    /// `issue_thread_async`: the issue's thread, opened under a notice in
    /// `channel` (else the default) when there is none.
    pub async fn issue_thread_async(&self, issue: &str, title: &str, channel: Option<&str>) -> Result<String, ApiError> {
        if let Some(existing) = self.model().thread_of_subject("issue", issue) {
            return Ok(existing.to_string());
        }
        let mut inner = self.locked().await;
        if let Some(existing) = inner.model.thread_of_subject("issue", issue) {
            return Ok(existing.to_string());
        }
        let place = channel.map(str::to_string).unwrap_or_else(|| inner.model.default_id());
        if inner.model.channel(&place).is_none_or(|c| c.r#type != "channel") {
            return Err(refused(t("server.channel.threadOnlyInChannel", &[])));
        }
        let written = self
            .write_async(
                &mut inner,
                Write {
                    thread: Some(ThreadSubject {
                        kind: SubjectKind::Issue,
                        id: issue.into(),
                        owner: String::new(),
                    }),
                    ..Write::new(&place, "system", MessageKind::Notice, title)
                },
            )
            .await?;
        Ok(written.thread)
    }

    /// Records pre-hire words in the issue's primary thread without triggering `DeliveryRouter`.
    pub async fn record_pre_hire_words_async(&self, issue: &str, title: &str, words: &str, send_key: Option<String>) -> Result<(), ApiError> {
        let trimmed = words.trim();
        if trimmed.is_empty() {
            return Ok(());
        }
        let thread = self.issue_thread_async(issue, title, None).await?;
        let viewer = local_user_id();
        let mut inner = self.locked().await;
        if inner.model.participant(&viewer).is_none() {
            let mut wtx = WriteTx::begin(&mut inner, &self.ctx.service).await?;
            wtx.ensure_human(&ParticipantId::local_user(), None).await?;
            wtx.commit().await?;
        }
        self.write_async(
            &mut inner,
            Write {
                send_key,
                skip_dispatch: true,
                read_by: Some(viewer),
                ..Write::new(&thread, &local_user_id(), MessageKind::Chat, trimmed)
            },
        )
        .await?;
        Ok(())
    }

    pub fn issue_thread_id(&self, issue: &str) -> Option<String> {
        self.model().thread_of_subject("issue", issue).map(str::to_string)
    }

    /// The newest 50 messages of an issue's thread.
    pub async fn issue_messages_async(&self, issue: &str) -> Result<Vec<AddressedMessage>, ApiError> {
        let Some(thread) = self.issue_thread_id(issue) else { return Ok(vec![]) };
        self.recent_async(&thread, 50).await
    }

    async fn recent_async(&self, channel: &str, n: i64) -> Result<Vec<AddressedMessage>, ApiError> {
        let model = self.snapshot.load_full();
        if model.channel(channel).is_none() {
            return Ok(vec![]);
        }
        let mut rows = self.ctx.service.channel.messages_before(channel, NO_NUMBER, n).await.q()?;
        rows.reverse();
        Ok(rows.iter().map(|r| model.addressed_of(r, &self.storage)).collect())
    }

    pub async fn search_async(&self, text: &str, channel: Option<&str>) -> Result<Vec<MessageHit>, ApiError> {
        let q = words::parse_search(text);
        if q.words.is_empty() && q.from.is_none() && q.r#in.is_none() && q.has.is_empty() && q.before.is_none() && q.after.is_none() {
            return Err(refused(t("server.channel.empty", &[])));
        }
        let model = self.snapshot.load_full();
        let mut scope = channel.unwrap_or("").to_string();
        if let Some(name) = &q.r#in {
            let named = model.channel_by_name(name).ok_or_else(|| {
                missing(
                    t(
                        "server.channel.noChannelNamed",
                        &[("name", name.as_str().into()), ("tags", model.channel_tags().into())],
                    ),
                    LookIn::Channel,
                )
            })?;
            scope = named.id.clone();
        }
        let rows = self
            .ctx
            .service
            .channel
            .search_messages(&SearchParams {
                text: &q.words,
                channel: &scope,
                sender: q.from.as_deref().unwrap_or(""),
                has_file: q.has.contains(&Has::File),
                has_image: q.has.contains(&Has::Image),
                has_link: q.has.contains(&Has::Link),
                after: q.after.unwrap_or(0),
                before: q.before.unwrap_or(i64::MAX),
                n: SEARCH_MAX,
            })
            .await
            .q()?;
        Ok(rows
            .into_iter()
            .map(|r| MessageHit {
                message: to_message(&r.row),
                channel: r.top_id.clone(),
                address: model.target_of_row(&r.channel_type, r.root_number, None, Some(&r.top_id), Some(&r.channel_name)),
            })
            .collect())
    }
}
