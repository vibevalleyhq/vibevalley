use gpui::Context;
use vibevalley_protocol::{HostAppletIdPayload, HostAppletInstallPayload, host_ops};
use vibevalley_server::gateway::bridge::BizCode;

use crate::hosted::Replier;
use crate::hosted::applet::AppletHost;

use super::super::Shell;
use super::reply_result;

impl Shell {
    pub(super) fn host_applet_list(&self, reply: Replier, cx: &mut Context<Self>) {
        self.run_applet_op::<host_ops::AppletList, _>(reply, cx, AppletHost::list);
    }

    pub(super) fn host_applet_install(&self, request: HostAppletInstallPayload, reply: Replier, cx: &mut Context<Self>) {
        self.run_applet_op::<host_ops::AppletInstall, _>(reply, cx, move || AppletHost::install_applet(request));
    }

    pub(super) fn host_applet_uninstall(&self, req: HostAppletIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.run_applet_op::<host_ops::AppletUninstall, _>(reply, cx, move || AppletHost::uninstall_applet(&req.note_id));
    }

    pub(super) fn host_applet_open(&self, req: HostAppletIdPayload, reply: Replier, cx: &mut Context<Self>) {
        self.run_applet_op::<host_ops::AppletOpen, _>(reply, cx, move || AppletHost::open_applet(&req.note_id));
    }

    fn run_applet_op<O, F>(&self, reply: Replier, cx: &mut Context<Self>, work: F)
    where
        O: vibevalley_protocol::wire::Op,
        O::Result: Send + 'static,
        F: FnOnce() -> Result<O::Result, crate::hosted::applet::AppletError> + Send + 'static,
    {
        Self::bg(cx, work, move |_, result, _| {
            reply_result::<O, _>(reply, BizCode::Refused, result);
        });
    }
}
