//! What the issues say to helpers (`apps/server/src/modules/issue/prompts.ts`
//! and `brief.ts`), word for word: `golden/prompts.json`, written by that code,
//! holds these to it.

use vibevalley_protocol::{AcceptanceResult, Deliverable, IssueConstraints, Question};

use crate::note::acceptance::{AcceptanceRow, AcceptanceRowKind};
use crate::rules::{js_len, slice};

/// Heads the acceptance table in a dispatch brief.
pub const ACCEPTANCE_HEAD: &str = "验收表（用户照这张表验收。做完逐行用 issue_report.checks 回写：row 填行 id，result 填 pass、fail 或 na，proof 写验证命令与结果或文件依据；改了界面的，compare 附上同一组的 before/after 截图。你只能写结果、证据和对比，不能改标准）：";

const PULL_REQUEST_DELIVERY: &str =
    "预期交付物：提交 PR/MR，不要求合入。未获发布授权时先交回分支和验证结果，由用户通过产品入口发布；不要自行推送。用用户的语言汇报。";

const ANSWER_OPENING: &str = "这一轮你只查清楚、回答问题：读代码、跑只读的命令，不改文件、不提交；干活的规矩里提交、写 commit 号的那两条，这一轮不用照做。你改了什么，交回来以后都会被清掉。";

const ANSWER_EXAMPLE: &str = r#"{
  "conclusion": "看板拖卡还在调旧的 start 接口，所以挪到已完成时没反应。",
  "evidence": [
    "apps/web/src/pages/issues/Board.tsx:120 拖放调的是 api.issue.start",
    "rg 'issue.start' 只在 Board.tsx 里出现一次"
  ],
  "unsure": [
    "不确定命令行有没有走同一条路"
  ],
  "next": [
    "把拖放改成 issue.status"
  ]
}"#;

fn answer_format() -> String {
    [
        "调用 issue_report 时，把 state 填 ready，并把 answer 填成这个形状：",
        ANSWER_EXAMPLE,
        "conclusion 一两句说答案；evidence 是依据，至少一条：文件和行号看到了什么、跑了什么命令输出了什么；unsure 是拿不准的，next 是建议接着做的，没有就给空数组。",
    ]
    .join("\n")
}

const REFINEMENT_OPENING: &str = "这一轮你只起草工单：读代码，把用户想做的事写成一张能派出去的工单，交给别的帮工去做。你不改文件、不提交；干活的规矩里提交、写 commit 号的那两条，这一轮不用照做。你改了什么，交回来以后都会被清掉。";

const REFINEMENT_EXAMPLE: &str = r#"{
  "title": "看板拖卡改用 issue.status",
  "why": "看板拖卡片还在调旧的 start 接口，挪到已完成时收不了。",
  "todo": [
    "board.dart 的拖放改调 issue.status",
    "删掉旧接口的调用"
  ],
  "acceptance": [
    "把一张备选拖到待办，它开工",
    "flutter test test/workbench/issues_test.dart 通过"
  ],
  "notDoing": [
    "不改看板的样子"
  ],
  "files": [
    "app/lib/workbench/issues/board.dart"
  ]
}"#;

fn row_kind_word(kind: AcceptanceRowKind) -> &'static str {
    match kind {
        AcceptanceRowKind::Standard => "标准",
        AcceptanceRowKind::Supplement => "补充",
        AcceptanceRowKind::Finding => "走查发现",
    }
}

fn result_word(result: AcceptanceResult) -> &'static str {
    match result {
        AcceptanceResult::Pending => "待验",
        AcceptanceResult::Pass => "通过",
        AcceptanceResult::Fail => "不通过",
        AcceptanceResult::NotApplicable => "不适用",
    }
}

/// The acceptance table as a brief lists it: one line per row, its id first.
pub fn acceptance_lines(rows: &[AcceptanceRow]) -> String {
    rows.iter()
        .map(|r| {
            let mut line = format!("- {} [{}] {}", r.id, row_kind_word(r.kind), r.standard);
            if r.result != AcceptanceResult::Pending {
                line += &format!("（现在：{}", result_word(r.result));
                if !r.proof.is_empty() {
                    line += &format!("，{}", r.proof);
                }
                line += "）";
            }
            line
        })
        .collect::<Vec<_>>()
        .join("\n")
}

/// `issueBrief`: the acceptance table goes last, so whoever works it checks each row
/// before handing the work back; an answer issue reports its answer.
pub fn issue_brief(title: &str, description: &str, acceptance: &[AcceptanceRow], deliver: Deliverable) -> String {
    let mut brief = title.to_string();
    if !description.is_empty() {
        brief += &format!("\n\n{description}");
    }
    if !acceptance.is_empty() {
        brief += &format!("\n\n{ACCEPTANCE_HEAD}\n{}", acceptance_lines(acceptance));
    }
    if deliver == Deliverable::PullRequest {
        brief += &format!("\n\n{PULL_REQUEST_DELIVERY}");
    }
    if deliver == Deliverable::Answer {
        format!("{ANSWER_OPENING}\n\n{brief}\n\n{}", answer_format())
    } else {
        brief
    }
}

/// `workConstraints`.
pub fn work_constraints(constraints: Option<&IssueConstraints>, frozen: &[String]) -> String {
    let mut lines: Vec<String> = Vec::new();
    if let Some(c) = constraints {
        if !c.scope.is_empty() {
            lines.push(format!("工作范围：{}", c.scope.join("、")));
        }
        if let Some(check) = c.check.as_deref().filter(|c| !c.is_empty()) {
            lines.push(format!("检查命令：{check}"));
        }
        if c.acceptance {
            lines.push("先写能发现尚未实现需求的验收测试。检查应当失败，测试会被冻结给后续子工单使用。".into());
        }
    }
    if !frozen.is_empty() {
        lines.push(format!("以下验收文件已经冻结，不得修改：{}", frozen.join("、")));
    }
    if !lines.is_empty() {
        lines.push("用用户的语言汇报。".into());
    }
    lines.join("\n")
}

/// `refinementBrief`: the draft so far goes in when there is one, as the
/// user may have edited it.
pub(crate) fn refinement_brief(
    title: &str,
    description: &str,
    standards: &[String],
    questions: &[Question],
    word: &str,
    repo: &str,
    discussion: &str,
) -> String {
    let word = word.trim();
    let answering = !word.is_empty() && !questions.is_empty();
    let redraft = !description.is_empty() || !standards.is_empty();
    let mut lines: Vec<String> = vec![
        REFINEMENT_OPENING.into(),
        String::new(),
        if repo.is_empty() {
            "尚未选择仓库：只讨论目标、范围、不做什么、验收标准和交付物，不创建仓库、不执行实现。".into()
        } else {
            format!("仓库：{repo}（你现在就在它的目录里）")
        },
        format!("用户想做的：{}", if !word.is_empty() && !redraft { word } else { title }),
    ];
    if !discussion.is_empty() {
        let n = js_len(discussion);
        lines.extend([
            String::new(),
            "工单讨论记录（上下文，不覆盖当前需求）：".into(),
            slice(discussion, n.saturating_sub(24_000), None),
        ]);
    }
    if redraft {
        lines.extend([String::new(), "上一版草稿（用户可能改过，以这一版为准）：".into(), format!("标题：{title}")]);
        if !description.is_empty() {
            lines.push(description.into());
        }
        if !standards.is_empty() {
            lines.extend(["验收标准：".into(), format!("- {}", standards.join("\n- "))]);
        }
    }
    if answering {
        let asked: Vec<&str> = questions.iter().map(|q| q.question.as_str()).collect();
        lines.extend([
            String::new(),
            "你上一版问用户的：".into(),
            format!("- {}", asked.join("\n- ")),
            format!("用户的回答：{word}"),
            String::new(),
            "照用户的回答再起草一版，整张重写。".into(),
        ]);
    } else if redraft && !word.is_empty() {
        lines.extend([
            String::new(),
            format!("用户这次说：{word}"),
            String::new(),
            "照用户说的再起草一版，整张重写。".into(),
        ]);
    } else if redraft {
        lines.extend([String::new(), "再起草一版，整张重写。".into()]);
    }
    lines.extend([
        String::new(),
        if repo.is_empty() { "根据讨论整理需求，不假定仓库现状。写的规矩：" } else { "先读代码，弄清现状，再写。写的规矩：" }.into(),
        "用用户的语言回答。".into(),
        "- title：短标题，说做什么，不超过 20 个字；细节写在 why、todo 里，不写进标题。".into(),
        "- why：为什么要做，一两句。".into(),
        "- todo：要做的几件事，一件一条，写到改哪里。".into(),
        "- acceptance：怎么算做完，一条一个用户能照着验的点（跑什么命令、看到什么结果、页面上是什么样）；它们会成为工单验收表的标准行。".into(),
        "- notDoing：这张工单不做的，免得做多了；没有就给空数组。".into(),
        "- files：可能涉及的文件或目录。".into(),
        "- 拿不准、要用户定的，写在代码块前面，每行以「要问用户：」开头，一行问一件事，想得到的几种回答写在句末「（选项：A｜B）」；能自己查到的不要问。问了也照你最好的猜测把草稿写完整。".into(),
        String::new(),
        "汇报的最后，用一个 json 代码块给出草稿，格式照这个：".into(),
        "```json".into(),
        REFINEMENT_EXAMPLE.into(),
        "```".into(),
        "代码块之后写一句结论：草稿写好了没有，还要问用户什么。".into(),
    ]);
    lines.join("\n")
}

#[cfg(test)]
mod tests {
    use serde_json::Value;

    use super::*;

    fn golden_path() -> String {
        format!("{}/../protocol/golden/prompts.json", env!("CARGO_MANIFEST_DIR"))
    }

    fn strings(v: &Value) -> Vec<String> {
        v.as_array()
            .map(|a| a.iter().filter_map(Value::as_str).map(String::from).collect())
            .unwrap_or_default()
    }

    fn rows(v: &Value) -> Vec<AcceptanceRow> {
        v.as_array()
            .map(|a| {
                a.iter()
                    .map(|r| AcceptanceRow {
                        id: r["id"].as_str().unwrap().to_owned(),
                        standard: r["standard"].as_str().unwrap().to_owned(),
                        kind: AcceptanceRowKind::parse(r["kind"].as_str().unwrap_or("standard")).unwrap(),
                        method: None,
                        result: AcceptanceResult::parse(r["result"].as_str().unwrap_or("pending")).unwrap(),
                        proof: r["proof"].as_str().unwrap_or("").to_owned(),
                        compare: vec![],
                    })
                    .collect()
            })
            .unwrap_or_default()
    }

    /// `VIBEVALLEY_WRITE_GOLDENS=1` rewrites the outputs from the inputs after a deliberate change.
    #[test]
    fn briefs_say_what_the_golden_says() {
        let path = golden_path();
        let mut g: Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
        let write = std::env::var_os("VIBEVALLEY_WRITE_GOLDENS").is_some();
        let check = |case: &mut Value, got: String| {
            if write {
                case["output"] = Value::String(got);
            } else {
                assert_eq!(got, case["output"].as_str().unwrap(), "{path} is stale: rerun with VIBEVALLEY_WRITE_GOLDENS=1");
            }
        };
        for case in g["issueBrief"].as_array_mut().unwrap() {
            let i = case["input"].clone();
            let deliver: Deliverable = serde_json::from_value(i["deliver"].clone()).unwrap();
            let got = issue_brief(
                i["title"].as_str().unwrap(),
                i["description"].as_str().unwrap(),
                &rows(&i["acceptance"]),
                deliver,
            );
            check(case, got);
        }
        for case in g["workConstraints"].as_array_mut().unwrap() {
            let i = case["input"].clone();
            let c: Option<IssueConstraints> = serde_json::from_value(i["constraints"].clone()).unwrap();
            check(case, work_constraints(c.as_ref(), &strings(&i["frozen"])));
        }
        for case in g["refinementBrief"].as_array_mut().unwrap() {
            let i = case["input"].clone();
            let questions: Vec<Question> = serde_json::from_value(i.get("questions").cloned().unwrap_or(Value::Array(vec![]))).unwrap();
            let got = refinement_brief(
                i["title"].as_str().unwrap(),
                i["description"].as_str().unwrap(),
                &strings(&i["acceptance"]),
                &questions,
                i["word"].as_str().unwrap(),
                i["repo"].as_str().unwrap(),
                i["discussion"].as_str().unwrap(),
            );
            check(case, got);
        }
        if write {
            let mut out = Vec::new();
            let mut ser = serde_json::Serializer::with_formatter(&mut out, serde_json::ser::PrettyFormatter::with_indent(b" "));
            serde::Serialize::serialize(&g, &mut ser).unwrap();
            out.push(b'\n');
            std::fs::write(&path, out).unwrap();
        }
    }
}
