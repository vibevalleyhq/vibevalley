macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "repo",
            RepoPrSubmit "repo.pr.submit" (SubmitBranch) -> (BranchPublication) { can: [User] },
            GithubGet "github.get" () -> (GitHubStatus) { can: [User, Remote] },
            GithubRefresh "github.refresh" () -> (GitHubStatus) { can: [User, Remote] },
            RepoList "repo.list" () -> (Vec<RepoSummary>) { can: [User, Remote, Orchestrator] },
            /// The first thing Create would refuse in this repo, without making it.
            RepoValidate "repo.validate" (NewRepo) -> (Validation) { can: [User, Remote] },
            RepoCreate "repo.create" (NewRepo) -> (RepoSummary) { can: [User, Remote] },
            RepoMount "repo.mount" (MountRepo) -> (RepoSummary) { can: [User, Remote] },
            RepoUnmount "repo.unmount" (RepoUnmountInput) -> () { about: ["id"], can: [User, Remote] },
            RepoLanguageList "repo.language.list" (RepoLanguageListInput) -> (RepoLanguages) { about: ["id"], can: [User, Remote] },
            RepoTemplateList "repo.template.list" (RepoTemplateListInput) -> (RepoTemplates) { about: ["id"], can: [User, Remote] },
            RepoActivityGet "repo.activity.get" (RepoActivityGetInput) -> (RepoActivity) { about: ["id"], can: [User, Remote] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
