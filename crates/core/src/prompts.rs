//! What the issues say to helpers (`apps/server/src/modules/issue/prompts.ts`
//! and `brief.ts`), word for word: `golden/prompts.json`, written by that code,
//! holds these to it.

use std::sync::LazyLock;

use serde::Deserialize;
use vibevalley_protocol::{AcceptanceResult, AcceptanceRow, AcceptanceRowKind, Deliverable, IssueConstraints, Question};

use crate::rules::{js_len, slice};

/// Heads the acceptance table in a dispatch brief.
pub const ACCEPTANCE_HEAD: &str = include_str!("../assets/acceptance_head.txt");

#[derive(Deserialize)]
struct RowKindCopy {
    standard: String,
    supplement: String,
    finding: String,
}

#[derive(Deserialize)]
struct ResultCopy {
    pending: String,
    pass: String,
    fail: String,
    not_applicable: String,
}

#[derive(Deserialize)]
struct AcceptanceCopy {
    now_prefix: String,
    proof_sep: String,
    close_paren: String,
}

#[derive(Deserialize)]
struct ConstraintsCopy {
    scope_prefix: String,
    list_sep: String,
    check_prefix: String,
    acceptance_test_first: String,
    frozen_prefix: String,
    report_in_user_lang: String,
}

#[derive(Deserialize)]
struct RefinementCopy {
    no_repo: String,
    repo_prefix: String,
    repo_suffix: String,
    user_wants_prefix: String,
    discussion_head: String,
    prev_draft_head: String,
    title_prefix: String,
    acceptance_head: String,
    prev_questions_head: String,
    user_answer_prefix: String,
    redraft_from_answer: String,
    user_said_prefix: String,
    redraft_from_said: String,
    redraft_plain: String,
    rules_no_repo: String,
    rules_with_repo: String,
    rules_lines: Vec<String>,
    json_intro: String,
    after_json_note: String,
}

#[derive(Deserialize)]
struct PromptCatalog {
    pull_request_delivery: String,
    answer_opening: String,
    answer_example: String,
    answer_format_head: String,
    answer_format_tail: String,
    refinement_opening: String,
    refinement_example: String,
    row_kind: RowKindCopy,
    result: ResultCopy,
    acceptance: AcceptanceCopy,
    constraints: ConstraintsCopy,
    refinement: RefinementCopy,
}

static PROMPTS: LazyLock<PromptCatalog> = LazyLock::new(|| serde_json::from_str(include_str!("../assets/prompts.json")).expect("valid core prompts.json"));

fn answer_format() -> String {
    let p = &*PROMPTS;
    [p.answer_format_head.as_str(), p.answer_example.as_str(), p.answer_format_tail.as_str()].join("\n")
}

fn row_kind_word(kind: AcceptanceRowKind) -> &'static str {
    let rk = &PROMPTS.row_kind;
    match kind {
        AcceptanceRowKind::Standard => &rk.standard,
        AcceptanceRowKind::Supplement => &rk.supplement,
        AcceptanceRowKind::Finding => &rk.finding,
    }
}

fn result_word(result: AcceptanceResult) -> &'static str {
    let rc = &PROMPTS.result;
    match result {
        AcceptanceResult::Pending => &rc.pending,
        AcceptanceResult::Pass => &rc.pass,
        AcceptanceResult::Fail => &rc.fail,
        AcceptanceResult::NotApplicable => &rc.not_applicable,
    }
}

/// The acceptance table as a brief lists it: one line per row, its id first.
pub fn acceptance_lines(rows: &[AcceptanceRow]) -> String {
    let ac = &PROMPTS.acceptance;
    rows.iter()
        .map(|r| {
            let mut line = format!("- {} [{}] {}", r.id, row_kind_word(r.kind), r.standard);
            if r.result != AcceptanceResult::Pending {
                line += &format!("{}{}", ac.now_prefix, result_word(r.result));
                if !r.proof.is_empty() {
                    line += &format!("{}{}", ac.proof_sep, r.proof);
                }
                line += &ac.close_paren;
            }
            line
        })
        .collect::<Vec<_>>()
        .join("\n")
}

/// `issueBrief`: the acceptance table goes last, so whoever works it checks each row
/// before handing the work back; an answer issue reports its answer.
pub fn issue_brief(title: &str, description: &str, acceptance: &[AcceptanceRow], deliver: Deliverable) -> String {
    let p = &*PROMPTS;
    let mut brief = title.to_string();
    if !description.is_empty() {
        brief += &format!("\n\n{description}");
    }
    if !acceptance.is_empty() {
        brief += &format!("\n\n{ACCEPTANCE_HEAD}\n{}", acceptance_lines(acceptance));
    }
    if deliver == Deliverable::PullRequest {
        brief += &format!("\n\n{}", p.pull_request_delivery);
    }
    if deliver == Deliverable::Answer {
        format!("{}\n\n{brief}\n\n{}", p.answer_opening, answer_format())
    } else {
        brief
    }
}

/// `workConstraints`.
pub fn work_constraints(constraints: Option<&IssueConstraints>, frozen: &[String]) -> String {
    let cc = &PROMPTS.constraints;
    let mut lines: Vec<String> = Vec::new();
    if let Some(c) = constraints {
        if !c.scope.is_empty() {
            lines.push(format!("{}{}", cc.scope_prefix, c.scope.join(&cc.list_sep)));
        }
        if let Some(check) = c.check.as_deref().filter(|c| !c.is_empty()) {
            lines.push(format!("{}{check}", cc.check_prefix));
        }
        if c.acceptance {
            lines.push(cc.acceptance_test_first.clone());
        }
    }
    if !frozen.is_empty() {
        lines.push(format!("{}{}", cc.frozen_prefix, frozen.join(&cc.list_sep)));
    }
    if !lines.is_empty() {
        lines.push(cc.report_in_user_lang.clone());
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
    let p = &*PROMPTS;
    let rc = &p.refinement;
    let word = word.trim();
    let answering = !word.is_empty() && !questions.is_empty();
    let redraft = !description.is_empty() || !standards.is_empty();
    let mut lines: Vec<String> = vec![
        p.refinement_opening.clone(),
        String::new(),
        if repo.is_empty() {
            rc.no_repo.clone()
        } else {
            format!("{}{repo}{}", rc.repo_prefix, rc.repo_suffix)
        },
        format!("{}{}", rc.user_wants_prefix, if !word.is_empty() && !redraft { word } else { title }),
    ];
    if !discussion.is_empty() {
        let n = js_len(discussion);
        lines.extend([String::new(), rc.discussion_head.clone(), slice(discussion, n.saturating_sub(24_000), None)]);
    }
    if redraft {
        lines.extend([String::new(), rc.prev_draft_head.clone(), format!("{}{title}", rc.title_prefix)]);
        if !description.is_empty() {
            lines.push(description.into());
        }
        if !standards.is_empty() {
            lines.extend([rc.acceptance_head.clone(), format!("- {}", standards.join("\n- "))]);
        }
    }
    if answering {
        let asked: Vec<&str> = questions.iter().map(|q| q.question.as_str()).collect();
        lines.extend([
            String::new(),
            rc.prev_questions_head.clone(),
            format!("- {}", asked.join("\n- ")),
            format!("{}{word}", rc.user_answer_prefix),
            String::new(),
            rc.redraft_from_answer.clone(),
        ]);
    } else if redraft && !word.is_empty() {
        lines.extend([
            String::new(),
            format!("{}{word}", rc.user_said_prefix),
            String::new(),
            rc.redraft_from_said.clone(),
        ]);
    } else if redraft {
        lines.extend([String::new(), rc.redraft_plain.clone()]);
    }
    lines.push(String::new());
    lines.push(if repo.is_empty() {
        rc.rules_no_repo.clone()
    } else {
        rc.rules_with_repo.clone()
    });
    lines.extend(rc.rules_lines.iter().cloned());
    lines.extend([
        String::new(),
        rc.json_intro.clone(),
        "```json".into(),
        p.refinement_example.clone(),
        "```".into(),
        rc.after_json_note.clone(),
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
