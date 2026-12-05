use crate::onig::options::FindOption;
use crate::onig::unicode::CharSet;
use crate::onig::unicode::segment::SegmentMode;

#[derive(Debug, Clone)]
pub struct ParsedPattern {
    pub expr: Expr,
    pub num_captures: usize,
    pub named_groups: Vec<(String, Vec<usize>)>,
    pub has_g_anchor: bool,
    pub whole_options: FindOption,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum QuantifierMode {
    Greedy,
    Lazy,
    Possessive,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Anchor {
    BeginLine,
    EndLine,
    BeginBuf,
    EndBuf,
    SemiEndBuf,
    BeginPosition,
    WordBoundary { ascii_only: bool },
    NotWordBoundary { ascii_only: bool },
    TextSegmentBoundary { mode: SegmentMode, negated: bool },
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LookaroundKind {
    PosLookahead,
    NegLookahead,
    PosLookbehind,
    NegLookbehind,
}

#[derive(Debug, Clone)]
pub enum BackrefTarget {
    /// One or more group indices (for duplicate group names, ordered highest-to-lowest
    /// so Oniguruma checks the most recently defined matching group first).
    Groups(Vec<usize>),
    /// Backreference with recursion level (e.g. `\k<name+0>`, `\k<1-1>`).
    WithLevel { groups: Vec<usize>, level: i32 },
}

#[derive(Debug, Clone)]
pub enum ConditionKind {
    BackrefValid { groups: Vec<usize>, level: Option<i32> },
    Expr(Box<Expr>),
}

#[derive(Debug, Clone)]
pub enum Expr {
    Empty,
    Fail,
    Literal {
        text: String,
        ignore_case: bool,
        ascii_icase: bool,
    },
    AnyChar {
        dot_all: bool,
    },
    GeneralNewline,
    TextSegment(SegmentMode),
    CharClass(CharSet),
    Anchor(Anchor),
    Keep,
    Seq(Vec<Expr>),
    Alt(Vec<Expr>),
    Repeat {
        expr: Box<Expr>,
        min: u32,
        max: Option<u32>,
        mode: QuantifierMode,
    },
    Capture {
        index: usize,
        expr: Box<Expr>,
    },
    Atomic(Box<Expr>),
    Lookaround {
        kind: LookaroundKind,
        expr: Box<Expr>,
    },
    Backref {
        target: BackrefTarget,
        ignore_case: bool,
        ascii_icase: bool,
    },
    /// Subroutine call (`\g<0>` calls whole regex, `\g<n>` calls capture group `n`).
    Call {
        target_group: usize,
    },
    Condition {
        cond: ConditionKind,
        then_branch: Box<Expr>,
        else_branch: Option<Box<Expr>>,
    },
    /// `(?~absent)` — matches shortest-to-longest string not containing `absent`.
    AbsentRepeater(Box<Expr>),
    /// `(?~|absent|expr)` — matches `expr` within a slice not containing `absent`.
    AbsentExpression {
        absent: Box<Expr>,
        expr: Box<Expr>,
    },
    /// `(?~|absent)` — limits remaining match range so it doesn't include `absent`.
    AbsentStopper(Box<Expr>),
    /// `(?~|)` — clears active absent stopper range limits.
    RangeClear,
}

impl Expr {
    /// Invokes `f` on every direct child `Expr` of `self`.
    pub fn for_each_child<'a>(&'a self, mut f: impl FnMut(&'a Expr)) {
        match self {
            Self::Seq(items) | Self::Alt(items) => {
                for item in items {
                    f(item);
                }
            }
            Self::Repeat { expr, .. }
            | Self::Capture { expr, .. }
            | Self::Atomic(expr)
            | Self::Lookaround { expr, .. }
            | Self::AbsentRepeater(expr)
            | Self::AbsentStopper(expr) => f(expr),
            Self::AbsentExpression { absent, expr } => {
                f(absent);
                f(expr);
            }
            Self::Condition {
                cond,
                then_branch,
                else_branch,
            } => {
                if let ConditionKind::Expr(e) = cond {
                    f(e);
                }
                f(then_branch);
                if let Some(e) = else_branch {
                    f(e);
                }
            }
            Self::Empty
            | Self::Fail
            | Self::Literal { .. }
            | Self::AnyChar { .. }
            | Self::GeneralNewline
            | Self::TextSegment(_)
            | Self::CharClass(_)
            | Self::Anchor(_)
            | Self::Keep
            | Self::Backref { .. }
            | Self::Call { .. }
            | Self::RangeClear => {}
        }
    }

    pub fn try_for_each_child<'a, E>(&'a self, mut f: impl FnMut(&'a Expr) -> Result<(), E>) -> Result<(), E> {
        let mut err = None;
        self.for_each_child(|child| {
            if err.is_none()
                && let Err(e) = f(child)
            {
                err = Some(e);
            }
        });
        match err {
            Some(e) => Err(e),
            None => Ok(()),
        }
    }

    pub fn visit_preorder<'a>(&'a self, f: &mut impl FnMut(&'a Expr)) {
        f(self);
        self.for_each_child(|child| child.visit_preorder(f));
    }

    pub fn any_node(&self, pred: &impl Fn(&Expr) -> bool) -> bool {
        if pred(self) {
            return true;
        }
        let mut found = false;
        self.for_each_child(|child| {
            if !found && child.any_node(pred) {
                found = true;
            }
        });
        found
    }

    pub fn contains_g_anchor(&self) -> bool {
        self.any_node(&|e| matches!(e, Self::Anchor(Anchor::BeginPosition)))
    }
}

pub fn collect_group_bodies<'a>(expr: &'a Expr, out: &mut [Option<&'a Expr>]) {
    expr.visit_preorder(&mut |e| {
        if let Expr::Capture { index, expr } = e {
            out[*index] = Some(expr);
        }
    });
}

pub fn expr_can_match_empty(expr: &Expr, group_bodies: &[Option<&Expr>]) -> bool {
    let mut visited = vec![false; group_bodies.len()];
    expr_can_match_empty_rec(expr, group_bodies, &mut visited)
}

fn expr_can_match_empty_rec(expr: &Expr, group_bodies: &[Option<&Expr>], visited: &mut [bool]) -> bool {
    match expr {
        Expr::Empty | Expr::Anchor(_) | Expr::Keep | Expr::Lookaround { .. } | Expr::RangeClear => true,
        Expr::Fail | Expr::AnyChar { .. } | Expr::GeneralNewline | Expr::TextSegment(_) | Expr::CharClass(_) => false,
        Expr::Literal { text, .. } => text.is_empty(),
        Expr::Backref { .. } => true,
        Expr::Seq(items) => items.iter().all(|i| expr_can_match_empty_rec(i, group_bodies, visited)),
        Expr::Alt(branches) => branches.iter().any(|b| expr_can_match_empty_rec(b, group_bodies, visited)),
        Expr::Repeat { expr, min, .. } => *min == 0 || expr_can_match_empty_rec(expr, group_bodies, visited),
        Expr::Capture { expr, .. } | Expr::Atomic(expr) => expr_can_match_empty_rec(expr, group_bodies, visited),
        Expr::Call { target_group } => {
            if visited[*target_group] {
                return true;
            }
            visited[*target_group] = true;
            let res = group_bodies[*target_group].is_some_and(|b| expr_can_match_empty_rec(b, group_bodies, visited));
            visited[*target_group] = false;
            res
        }
        Expr::Condition { then_branch, else_branch, .. } => {
            expr_can_match_empty_rec(then_branch, group_bodies, visited)
                || else_branch.as_deref().is_none_or(|e| expr_can_match_empty_rec(e, group_bodies, visited))
        }
        Expr::AbsentRepeater(_) | Expr::AbsentStopper(_) => true,
        Expr::AbsentExpression { expr, .. } => expr_can_match_empty_rec(expr, group_bodies, visited),
    }
}
