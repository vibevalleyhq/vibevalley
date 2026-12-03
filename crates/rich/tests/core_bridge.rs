use nsh_core::element::FunctionKind;
use nsh_js::{Host, HostOptions};
use vibevalley_rich::registry;

#[test]
fn registry_exports_sync_vv_core_functions() {
    let set = registry();
    assert!(
        set.undocumented().is_empty(),
        "VvCore and all exported methods must be documented: {:?}",
        set.undocumented()
    );

    let modules = set.module_specs();
    let core_mod = modules
        .iter()
        .find(|m| m.name == "VvCore")
        .expect("vibevalley/rich registry must register VvCore module");
    assert!(core_mod.flat, "VvCore must be flat on nativeModule(\"vibevalley/rich\")");

    for name in [
        "parseCompareSpec",
        "splitCompareBlocks",
        "formatCompareBlock",
        "parseBoardTokens",
        "collapsedStepSummary",
        "markdownToBlocks",
        "parseInlineSpans",
        "parseIssueRef",
    ] {
        let func = core_mod
            .functions
            .iter()
            .find(|f| f.name == name)
            .unwrap_or_else(|| panic!("VvCore must export {name}"));
        assert_eq!(func.kind, FunctionKind::Sync, "{name} must be sync");
    }

    // Derivations over protocol entities come projected on slices and frames, never round-tripped through VvCore.
    for retired in [
        "computeSchedule",
        "projectTrajectory",
        "waterfallWidths",
        "projectChatSession",
        "extractToolTarget",
        "formatToolDetails",
        "parseTodoChecklist",
        "readableInput",
        "mergeSteps",
    ] {
        assert!(core_mod.functions.iter().all(|f| f.name != retired), "VvCore must not export {retired}");
    }
}

#[test]
fn quickjs_native_module_calls_vv_core_synchronously() {
    let options = HostOptions {
        ui_sets: vec![nsh_base::registry(), registry()],
        ..HostOptions::default()
    };
    let host = Host::with_options(options).expect("QuickJS host with vibevalley/rich UI set");

    let script = r###"
        import { nativeModule } from "nsh";
        const rich = nativeModule("vibevalley/rich");

        const cmp = rich.parseCompareSpec(JSON.stringify({ image: { url: "file:///a.png" } }));
        if (cmp.image?.url !== "file:///a.png") throw new Error("parseCompareSpec failed");
        if (rich.parseCompareSpec("{bad") !== null) throw new Error("expected null for malformed compare JSON");
        if (!rich.formatCompareBlock(cmp).startsWith("```compare")) throw new Error("formatCompareBlock failed");

        const segs = rich.splitCompareBlocks("Hi\n\n```compare\n{\"image\":{\"url\":\"file:///a.png\"}}\n```");
        if (segs.length !== 2 || segs[1].kind !== "compare") throw new Error("splitCompareBlocks failed");

        const tokens = rich.parseBoardTokens("@verifier [done] #12");
        if (tokens[0].kind !== "mention" || tokens[2].kind !== "tag" || tokens[4].kind !== "seq") {
            throw new Error("parseBoardTokens failed");
        }

        const hashRef = rich.parseIssueRef(" #12 ");
        if (hashRef.id !== "12" || hashRef.number !== 12) throw new Error("parseIssueRef #12 failed");
        const idRef = rich.parseIssueRef("i12");
        if (idRef.id !== "i12" || idRef.number != null) throw new Error("parseIssueRef i12 must stay an id, not number 12");
        if (rich.parseIssueRef(" # ") !== null) throw new Error("parseIssueRef blank must be null");

        const summary = rich.collapsedStepSummary("user/message", "【现在】10:00\n[来源：用户]\n用户说：修 bug");
        if (summary !== "修 bug") throw new Error("collapsedStepSummary failed: " + summary);

        const blocks = rich.markdownToBlocks("## Roadmap\n- Ship UI\n- [x] Run checks\n> Ship small\n---\n$$E = mc^2$$\n");
        if (!blocks.some((b) => b.type === "heading" && b.text === "Roadmap")) throw new Error("markdownToBlocks heading failed");
        if (!blocks.some((b) => b.type === "bulleted" && b.text === "Ship UI")) throw new Error("markdownToBlocks list failed");
        const ordinals = rich.docListOrdinals([true, true, false, true]);
        if (ordinals.join(",") !== "1,2,0,1") throw new Error("docListOrdinals failed: " + ordinals.join(","));
        if (!blocks.some((b) => b.type === "todo" && b.checked && b.text === "Run checks")) throw new Error("markdownToBlocks todo failed");
        if (!blocks.some((b) => b.type === "quote" && b.text === "Ship small")) throw new Error("markdownToBlocks quote failed");
        if (!blocks.some((b) => b.type === "divider")) throw new Error("markdownToBlocks divider failed");
        if (!blocks.some((b) => b.type === "math" && b.expression === "E = mc^2")) throw new Error("markdownToBlocks math failed");

        const spans = rich.parseInlineSpans("**未闭合的粗体、*斜体里有 **粗体** 嵌套*");
        if (spans.length !== 4 || spans[0].text !== "**未闭合的粗体、" || spans[0].marks.length !== 0) {
            throw new Error("parseInlineSpans unclosed bold failed: " + JSON.stringify(spans));
        }
        if (spans[2].text !== "粗体" || spans[2].marks.map((m) => m.kind).join(",") !== "bold,italic") {
            throw new Error("parseInlineSpans nested bold+italic failed: " + JSON.stringify(spans));
        }

        const refSpans = rich.parseInlineSpans("See **[[note:n1|Spec]]**, #166/#169, 中文后紧跟#1, [api `v1`](https://vibevalley.dev)");
        const refs = refSpans.filter((s) => s.kind === "ref").map((s) => `${s.target.kind}:${s.target.id}`);
        if (refs.join(",") !== "note:n1,issueNumber:166,issueNumber:169") {
            throw new Error("parseInlineSpans refs failed: " + JSON.stringify(refSpans));
        }
        if (refSpans[1].marks.map((m) => m.kind).join(",") !== "bold") {
            throw new Error("parseInlineSpans outer ref mark failed: " + JSON.stringify(refSpans[1]));
        }
        const linkCode = refSpans.find((s) => s.kind === "text" && s.text === "v1");
        if (!linkCode || linkCode.marks.map((m) => m.kind).join(",") !== "link,code" || linkCode.marks[0].href !== "https://vibevalley.dev") {
            throw new Error("parseInlineSpans link+code failed: " + JSON.stringify(linkCode));
        }
    "###;

    host.eval_source(script)
        .expect("QuickJS eval calling nativeModule(\"vibevalley/rich\") VvCore functions should succeed");
}
