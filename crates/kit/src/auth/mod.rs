//! Ring 0 domain-agnostic authorization primitives (`Decision`, `AuthDenied`, `Policy`, `Gate`).
//!
//! Aligned with Laravel's `Gate` / `Policy` model: pure, stateless, zero workspace dependencies,
//! and integrated with [`crate::core::fault::Reportable`] (`ErrorClass::Forbidden`, non-reporting).

use std::borrow::Cow;

use crate::core::fault::{ErrorClass, Reportable};

/// Typed authorization denial carrying a human-readable reason.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{0}")]
pub struct AuthDenied(pub Cow<'static, str>);

impl AuthDenied {
    pub fn new(message: impl Into<Cow<'static, str>>) -> Self {
        Self(message.into())
    }

    pub fn message(&self) -> &str {
        &self.0
    }
}

impl Reportable for AuthDenied {
    fn error_class(&self) -> ErrorClass {
        ErrorClass::Forbidden
    }

    fn should_report(&self) -> bool {
        false
    }

    fn client_message(&self) -> Cow<'_, str> {
        Cow::Borrowed(&self.0)
    }
}

/// Outcome of evaluating a [`Policy`] for a `(Principal, Action)` pair.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Decision {
    Allow,
    Deny(Cow<'static, str>),
}

impl Decision {
    pub const fn allow() -> Self {
        Self::Allow
    }

    pub fn deny(msg: impl Into<Cow<'static, str>>) -> Self {
        Self::Deny(msg.into())
    }

    pub const fn is_allowed(&self) -> bool {
        matches!(self, Self::Allow)
    }

    pub const fn is_denied(&self) -> bool {
        !self.is_allowed()
    }

    pub fn into_result(self) -> Result<(), AuthDenied> {
        match self {
            Self::Allow => Ok(()),
            Self::Deny(reason) => Err(AuthDenied(reason)),
        }
    }
}

/// Pure authorization policy deciding whether `principal` may perform `action`.
pub trait Policy<Principal, Action>: Send + Sync {
    fn check(&self, principal: &Principal, action: &Action) -> Decision;
}

/// Policy combinator requiring both `first` and `second` to allow (short-circuiting on first denial).
#[derive(Debug, Clone, Copy)]
pub struct AllOf<A, B>(pub A, pub B);

impl<P, Act, A, B> Policy<P, Act> for AllOf<A, B>
where
    A: Policy<P, Act>,
    B: Policy<P, Act>,
{
    fn check(&self, principal: &P, action: &Act) -> Decision {
        match self.0.check(principal, action) {
            Decision::Allow => self.1.check(principal, action),
            denied => denied,
        }
    }
}

/// Policy combinator allowing if either `first` or `second` allows (returning the second denial if both deny).
#[derive(Debug, Clone, Copy)]
pub struct AnyOf<A, B>(pub A, pub B);

impl<P, Act, A, B> Policy<P, Act> for AnyOf<A, B>
where
    A: Policy<P, Act>,
    B: Policy<P, Act>,
{
    fn check(&self, principal: &P, action: &Act) -> Decision {
        match self.0.check(principal, action) {
            Decision::Allow => Decision::Allow,
            Decision::Deny(_) => self.1.check(principal, action),
        }
    }
}

/// Stateless authorization gate evaluating any [`Policy`].
#[derive(Debug, Default, Clone, Copy)]
pub struct Gate;

impl Gate {
    pub fn allows<P, A, Pol: Policy<P, A> + ?Sized>(policy: &Pol, principal: &P, action: &A) -> bool {
        policy.check(principal, action).is_allowed()
    }

    pub fn denies<P, A, Pol: Policy<P, A> + ?Sized>(policy: &Pol, principal: &P, action: &A) -> bool {
        policy.check(principal, action).is_denied()
    }

    pub fn authorize<P, A, Pol: Policy<P, A> + ?Sized>(policy: &Pol, principal: &P, action: &A) -> Result<(), AuthDenied> {
        policy.check(principal, action).into_result()
    }
}

/// Convenience free function equivalent to [`Gate::authorize`].
pub fn authorize<P, A, Pol: Policy<P, A> + ?Sized>(policy: &Pol, principal: &P, action: &A) -> Result<(), AuthDenied> {
    Gate::authorize(policy, principal, action)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    enum Role {
        Admin,
        Member,
        Guest,
    }

    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    enum Action {
        Read,
        Write,
    }

    struct RolePolicy;

    impl Policy<Role, Action> for RolePolicy {
        fn check(&self, principal: &Role, action: &Action) -> Decision {
            match (principal, action) {
                (Role::Admin, _) | (Role::Member, Action::Read) => Decision::allow(),
                (Role::Member, Action::Write) => Decision::deny("members cannot write"),
                (Role::Guest, _) => Decision::deny(format!("guests cannot {action:?}")),
            }
        }
    }

    struct NonGuestPolicy;

    impl Policy<Role, Action> for NonGuestPolicy {
        fn check(&self, principal: &Role, _action: &Action) -> Decision {
            if *principal == Role::Guest {
                Decision::deny("guest blocked")
            } else {
                Decision::allow()
            }
        }
    }

    struct ReadOnlyPolicy;

    impl Policy<Role, Action> for ReadOnlyPolicy {
        fn check(&self, _principal: &Role, action: &Action) -> Decision {
            match action {
                Action::Read => Decision::allow(),
                Action::Write => Decision::deny("read-only mode"),
            }
        }
    }

    #[test]
    fn decision_and_gate_allow_and_deny() {
        assert!(Decision::allow().is_allowed());
        assert!(!Decision::allow().is_denied());
        assert!(Decision::allow().into_result().is_ok());

        let denied = Decision::deny("nope");
        assert!(!denied.is_allowed());
        assert!(denied.is_denied());
        let err = denied.into_result().unwrap_err();
        assert_eq!(err, AuthDenied::new("nope"));
        assert_eq!(err.message(), "nope");
        assert_eq!(err.to_string(), "nope");

        assert!(Gate::allows(&RolePolicy, &Role::Admin, &Action::Write));
        assert!(!Gate::denies(&RolePolicy, &Role::Admin, &Action::Write));
        assert!(Gate::authorize(&RolePolicy, &Role::Admin, &Action::Write).is_ok());

        assert!(!Gate::allows(&RolePolicy, &Role::Member, &Action::Write));
        assert!(Gate::denies(&RolePolicy, &Role::Member, &Action::Write));
        let err = authorize(&RolePolicy, &Role::Member, &Action::Write).unwrap_err();
        assert_eq!(err.message(), "members cannot write");
    }

    #[test]
    fn auth_denied_implements_reportable_as_non_reporting_forbidden() {
        let err = AuthDenied::new("forbidden resource");
        assert_eq!(err.error_class(), ErrorClass::Forbidden);
        assert!(!err.should_report());
        assert_eq!(err.client_message(), "forbidden resource");
        let wire = err.to_wire();
        assert_eq!(wire.class, ErrorClass::Forbidden);
        assert_eq!(wire.message, "forbidden resource");
        assert_eq!(wire.retry_after_ms, None);
    }

    #[test]
    fn policy_composition_all_of_and_any_of() {
        let all = AllOf(NonGuestPolicy, ReadOnlyPolicy);
        assert!(Gate::allows(&all, &Role::Admin, &Action::Read));
        assert_eq!(Gate::authorize(&all, &Role::Admin, &Action::Write).unwrap_err().message(), "read-only mode");
        assert_eq!(Gate::authorize(&all, &Role::Guest, &Action::Read).unwrap_err().message(), "guest blocked");

        let any = AnyOf(RolePolicy, ReadOnlyPolicy);
        assert!(Gate::allows(&any, &Role::Admin, &Action::Write));
        assert!(Gate::allows(&any, &Role::Guest, &Action::Read));
        assert_eq!(Gate::authorize(&any, &Role::Guest, &Action::Write).unwrap_err().message(), "read-only mode");
    }
}
