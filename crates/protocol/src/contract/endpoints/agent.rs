macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "agent",
            AgentList "agent.list" () -> (Vec<Agent>) { can: [User, Remote] },
            /// The issues of each profile as it would be dispatched now; a draft not saved yet too.
            AgentValidate "agent.validate" (AgentValidateRequest) -> (Vec<AgentValidation>) { can: [User, Remote] },
            /// Create allocates an identity; callers with an existing identity use save.
            AgentCreate "agent.create" (Agent) -> (Agent) { can: [User] },
            AgentUpdate "agent.update" (Agent) -> (Agent) { about: ["id"], can: [User] },
            /// Idempotently register or update an external coding agent teammate with a W-XX code.
            AgentRegister "agent.register" (AgentRegisterInput) -> (Agent) { about: ["id"], can: [User, Remote] },
            AgentDelete "agent.delete" (AgentDeleteInput) -> () { about: ["id"], can: [User], dry_run: "agent.previewDelete" },
            /// What delete would do, refused as it would be; nothing changes.
            AgentPreviewDelete "agent.previewDelete" (AgentDeleteInput) -> (Preview) { about: ["id"], can: [User] },
            /// The templates a profile can be installed from: the built-in ones, then those added on this machine.
            AgentTemplateList "agent.template.list" () -> (Vec<AgentTemplate>) { can: [User, Remote] },
            /// A new profile from a template; installing one again makes another.
            AgentTemplateInstall "agent.template.install" (AgentTemplateInstallInput) -> (Agent) { about: ["id"], can: [User] },
            /// A profile made again from its template's version now.
            AgentTemplateUpdate "agent.template.update" (AgentTemplateUpdateInput) -> (Agent) { about: ["agent"], can: [User] },
            /// A template folder on this machine copied in beside the built-in ones; nothing is installed.
            AgentTemplateAdd "agent.template.add" (AgentTemplateAddInput) -> (AgentTemplate) { about: ["path"], can: [User] },
            /// An added template gone; the profiles installed from it stay.
            AgentTemplateDelete "agent.template.delete" (AgentDeleteInput) -> () { about: ["id"], can: [User] },
            SkillList "skill.list" () -> (Vec<Skill>) { can: [User, Remote] },
            /// Create allocates an identity; callers with an existing identity use save.
            SkillCreate "skill.create" (Skill) -> (Skill) { can: [User] },
            SkillUpdate "skill.update" (Skill) -> (Skill) { about: ["id"], can: [User] },
            SkillDelete "skill.delete" (SkillDeleteInput) -> () { about: ["id"], can: [User] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
