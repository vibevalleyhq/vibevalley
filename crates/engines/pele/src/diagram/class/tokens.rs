use super::types::RelationType;

crate::diagram::common::define_named_token!(pub enum Tok {
    End => "$end",
    Error => "INVALID",
    ClassDiagram => "CLASS_DIAGRAM",
    Newline => "NEWLINE",
    Eof => "EOF",
    Sqs => "SQS",
    Str => "STR",
    Sqe => "SQE",
    Dot => "DOT",
    GenericType => "GENERICTYPE",
    Label => "LABEL",
    AccTitle => "acc_title",
    AccTitleValue => "acc_title_value",
    AccDescr => "acc_descr",
    AccDescrValue => "acc_descr_value",
    AccDescrMultilineValue => "acc_descr_multiline_value",
    StructStart => "STRUCT_START",
    StructStop => "STRUCT_STOP",
    Namespace => "NAMESPACE",
    StyleSeparator => "STYLE_SEPARATOR",
    AnnotationStart => "ANNOTATION_START",
    AnnotationEnd => "ANNOTATION_END",
    Class => "CLASS",
    Member => "MEMBER",
    NoteFor => "NOTE_FOR",
    Note => "NOTE",
    ClassDef => "CLASSDEF",
    Alpha => "ALPHA",
    Comma => "COMMA",
    DirectionTb => "direction_tb",
    DirectionBt => "direction_bt",
    DirectionRl => "direction_rl",
    DirectionLr => "direction_lr",
    Aggregation => "AGGREGATION",
    Extension => "EXTENSION",
    Composition => "COMPOSITION",
    Dependency => "DEPENDENCY",
    Lollipop => "LOLLIPOP",
    Line => "LINE",
    DottedLine => "DOTTED_LINE",
    Callback => "CALLBACK",
    Link => "LINK",
    LinkTarget => "LINK_TARGET",
    Click => "CLICK",
    CallbackName => "CALLBACK_NAME",
    CallbackArgs => "CALLBACK_ARGS",
    Href => "HREF",
    Style => "STYLE",
    CssClass => "CSSCLASS",
    Colon => "COLON",
    Brkt => "BRKT",
    Pct => "PCT",
    Minus => "MINUS",
    UnicodeText => "UNICODE_TEXT",
    BquoteStr => "BQUOTE_STR",
    EdgeState => "EDGE_STATE",
    EofInStruct => "EOF_IN_STRUCT",
    OpenInStruct => "OPEN_IN_STRUCT",
    Plus => "PLUS",
    Equals => "EQUALS",
    Punctuation => "PUNCTUATION",
});

impl Tok {
    pub const fn is_alphanum(self) -> bool {
        match self {
            Self::UnicodeText | Self::Alpha | Self::Minus => true,
            Self::End
            | Self::Error
            | Self::ClassDiagram
            | Self::Newline
            | Self::Eof
            | Self::Sqs
            | Self::Str
            | Self::Sqe
            | Self::Dot
            | Self::GenericType
            | Self::Label
            | Self::AccTitle
            | Self::AccTitleValue
            | Self::AccDescr
            | Self::AccDescrValue
            | Self::AccDescrMultilineValue
            | Self::StructStart
            | Self::StructStop
            | Self::Namespace
            | Self::StyleSeparator
            | Self::AnnotationStart
            | Self::AnnotationEnd
            | Self::Class
            | Self::Member
            | Self::NoteFor
            | Self::Note
            | Self::ClassDef
            | Self::Comma
            | Self::DirectionTb
            | Self::DirectionBt
            | Self::DirectionRl
            | Self::DirectionLr
            | Self::Aggregation
            | Self::Extension
            | Self::Composition
            | Self::Dependency
            | Self::Lollipop
            | Self::Line
            | Self::DottedLine
            | Self::Callback
            | Self::Link
            | Self::LinkTarget
            | Self::Click
            | Self::CallbackName
            | Self::CallbackArgs
            | Self::Href
            | Self::Style
            | Self::CssClass
            | Self::Colon
            | Self::Brkt
            | Self::Pct
            | Self::BquoteStr
            | Self::EdgeState
            | Self::EofInStruct
            | Self::OpenInStruct
            | Self::Plus
            | Self::Equals
            | Self::Punctuation => false,
        }
    }

    pub const fn is_style_part(self) -> bool {
        match self {
            Self::Alpha | Self::Colon | Self::Brkt | Self::Style | Self::Pct | Self::Label => true,
            Self::End
            | Self::Error
            | Self::ClassDiagram
            | Self::Newline
            | Self::Eof
            | Self::Sqs
            | Self::Str
            | Self::Sqe
            | Self::Dot
            | Self::GenericType
            | Self::AccTitle
            | Self::AccTitleValue
            | Self::AccDescr
            | Self::AccDescrValue
            | Self::AccDescrMultilineValue
            | Self::StructStart
            | Self::StructStop
            | Self::Namespace
            | Self::StyleSeparator
            | Self::AnnotationStart
            | Self::AnnotationEnd
            | Self::Class
            | Self::Member
            | Self::NoteFor
            | Self::Note
            | Self::ClassDef
            | Self::Comma
            | Self::DirectionTb
            | Self::DirectionBt
            | Self::DirectionRl
            | Self::DirectionLr
            | Self::Aggregation
            | Self::Extension
            | Self::Composition
            | Self::Dependency
            | Self::Lollipop
            | Self::Line
            | Self::DottedLine
            | Self::Callback
            | Self::Link
            | Self::LinkTarget
            | Self::Click
            | Self::CallbackName
            | Self::CallbackArgs
            | Self::Href
            | Self::CssClass
            | Self::Minus
            | Self::UnicodeText
            | Self::BquoteStr
            | Self::EdgeState
            | Self::EofInStruct
            | Self::OpenInStruct
            | Self::Plus
            | Self::Equals
            | Self::Punctuation => false,
        }
    }

    pub const fn relation_end(self) -> Option<RelationType> {
        match self {
            Self::Aggregation => Some(RelationType::Aggregation),
            Self::Extension => Some(RelationType::Extension),
            Self::Composition => Some(RelationType::Composition),
            Self::Dependency => Some(RelationType::Dependency),
            Self::Lollipop => Some(RelationType::Lollipop),
            Self::End
            | Self::Error
            | Self::ClassDiagram
            | Self::Newline
            | Self::Eof
            | Self::Sqs
            | Self::Str
            | Self::Sqe
            | Self::Dot
            | Self::GenericType
            | Self::Label
            | Self::AccTitle
            | Self::AccTitleValue
            | Self::AccDescr
            | Self::AccDescrValue
            | Self::AccDescrMultilineValue
            | Self::StructStart
            | Self::StructStop
            | Self::Namespace
            | Self::StyleSeparator
            | Self::AnnotationStart
            | Self::AnnotationEnd
            | Self::Class
            | Self::Member
            | Self::NoteFor
            | Self::Note
            | Self::ClassDef
            | Self::Alpha
            | Self::Comma
            | Self::DirectionTb
            | Self::DirectionBt
            | Self::DirectionRl
            | Self::DirectionLr
            | Self::Line
            | Self::DottedLine
            | Self::Callback
            | Self::Link
            | Self::LinkTarget
            | Self::Click
            | Self::CallbackName
            | Self::CallbackArgs
            | Self::Href
            | Self::Style
            | Self::CssClass
            | Self::Colon
            | Self::Brkt
            | Self::Pct
            | Self::Minus
            | Self::UnicodeText
            | Self::BquoteStr
            | Self::EdgeState
            | Self::EofInStruct
            | Self::OpenInStruct
            | Self::Plus
            | Self::Equals
            | Self::Punctuation => None,
        }
    }
}
