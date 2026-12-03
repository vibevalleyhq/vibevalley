crate::diagram::common::define_named_token!(pub enum C4Token {
    End => "$end",
    Error => "INVALID",
    DirectionTb => "direction_tb",
    DirectionBt => "direction_bt",
    DirectionRl => "direction_rl",
    DirectionLr => "direction_lr",
    Title => "title",
    AccDescription => "accDescription",
    AccTitle => "acc_title",
    AccTitleValue => "acc_title_value",
    AccDescr => "acc_descr",
    AccDescrValue => "acc_descr_value",
    AccDescrMultilineValue => "acc_descr_multiline_value",
    Newline => "NEWLINE",
    C4Context => "C4_CONTEXT",
    C4Container => "C4_CONTAINER",
    C4Component => "C4_COMPONENT",
    C4Dynamic => "C4_DYNAMIC",
    C4Deployment => "C4_DEPLOYMENT",
    Person => "PERSON",
    PersonExt => "PERSON_EXT",
    System => "SYSTEM",
    SystemDb => "SYSTEM_DB",
    SystemQueue => "SYSTEM_QUEUE",
    SystemExt => "SYSTEM_EXT",
    SystemExtDb => "SYSTEM_EXT_DB",
    SystemExtQueue => "SYSTEM_EXT_QUEUE",
    Container => "CONTAINER",
    ContainerDb => "CONTAINER_DB",
    ContainerQueue => "CONTAINER_QUEUE",
    ContainerExt => "CONTAINER_EXT",
    ContainerExtDb => "CONTAINER_EXT_DB",
    ContainerExtQueue => "CONTAINER_EXT_QUEUE",
    Component => "COMPONENT",
    ComponentDb => "COMPONENT_DB",
    ComponentQueue => "COMPONENT_QUEUE",
    ComponentExt => "COMPONENT_EXT",
    ComponentExtDb => "COMPONENT_EXT_DB",
    ComponentExtQueue => "COMPONENT_EXT_QUEUE",
    EnterpriseBoundary => "ENTERPRISE_BOUNDARY",
    SystemBoundary => "SYSTEM_BOUNDARY",
    Boundary => "BOUNDARY",
    ContainerBoundary => "CONTAINER_BOUNDARY",
    Node => "NODE",
    NodeL => "NODE_L",
    NodeR => "NODE_R",
    Rel => "REL",
    BiRel => "BIREL",
    RelU => "REL_U",
    RelD => "REL_D",
    RelL => "REL_L",
    RelR => "REL_R",
    RelB => "REL_B",
    RelIndex => "REL_INDEX",
    UpdateElStyle => "UPDATE_EL_STYLE",
    UpdateRelStyle => "UPDATE_REL_STYLE",
    UpdateLayoutConfig => "UPDATE_LAYOUT_CONFIG",
    EofInStruct => "EOF_IN_STRUCT",
    AttributeEmpty => "ATTRIBUTE_EMPTY",
    Str => "STR",
    StrKey => "STR_KEY",
    StrValue => "STR_VALUE",
    LBrace => "LBRACE",
    RBrace => "RBRACE",
    Eof => "EOF",
});

impl C4Token {
    pub const fn is_header(self) -> bool {
        matches!(
            self,
            Self::C4Context | Self::C4Container | Self::C4Component | Self::C4Dynamic | Self::C4Deployment
        )
    }

    pub const fn is_other(self) -> bool {
        matches!(
            self,
            Self::Title | Self::AccDescription | Self::AccTitle | Self::AccDescr | Self::AccDescrMultilineValue
        )
    }

    pub const fn is_diagram(self) -> bool {
        matches!(
            self,
            Self::Person
                | Self::PersonExt
                | Self::System
                | Self::SystemDb
                | Self::SystemQueue
                | Self::SystemExt
                | Self::SystemExtDb
                | Self::SystemExtQueue
                | Self::Container
                | Self::ContainerDb
                | Self::ContainerQueue
                | Self::ContainerExt
                | Self::ContainerExtDb
                | Self::ContainerExtQueue
                | Self::Component
                | Self::ComponentDb
                | Self::ComponentQueue
                | Self::ComponentExt
                | Self::ComponentExtDb
                | Self::ComponentExtQueue
                | Self::EnterpriseBoundary
                | Self::SystemBoundary
                | Self::Boundary
                | Self::ContainerBoundary
                | Self::Node
                | Self::NodeL
                | Self::NodeR
                | Self::Rel
                | Self::BiRel
                | Self::RelU
                | Self::RelD
                | Self::RelL
                | Self::RelR
                | Self::RelB
                | Self::RelIndex
                | Self::UpdateElStyle
                | Self::UpdateRelStyle
                | Self::UpdateLayoutConfig
        )
    }
}
