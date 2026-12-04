// Mermaid's token types, in an order that makes its token categories ranges:
// WORD is Usecase..=Identifier, and LABEL_TEXT is Usecase..=LabelSymbol.
crate::diagram::common::define_named_token!(#[repr(u8)]
pub enum UsecaseToken {
    Eof = 0 => "EOF",
    Usecase = 1 => "USECASE",
    Actor = 2 => "ACTOR",
    SystemBoundary = 3 => "SYSTEM_BOUNDARY",
    End = 4 => "END",
    Direction = 5 => "DIRECTION",
    Td = 6 => "TD",
    Tb = 7 => "TB",
    Bt = 8 => "BT",
    Lr = 9 => "LR",
    Rl = 10 => "RL",
    Note = 11 => "NOTE",
    For = 12 => "FOR",
    Json = 13 => "JSON",
    ClassDef = 14 => "CLASS_DEF",
    Class = 15 => "CLASS",
    Style = 16 => "STYLE",
    Include = 17 => "INCLUDE",
    Extend = 18 => "EXTEND",
    True = 19 => "TRUE",
    False = 20 => "FALSE",
    Identifier = 21 => "IDENTIFIER",
    Number = 22 => "NUMBER",
    At = 23 => "AT",
    Comma = 24 => "COMMA",
    Colon = 25 => "COLON",
    HashColor = 26 => "HASH_COLOR",
    CssIdentifier = 27 => "CSS_IDENTIFIER",
    CssEscapedComma = 28 => "CSS_ESCAPED_COMMA",
    Dash = 29 => "DASH",
    Dot = 30 => "DOT",
    Percent = 31 => "PERCENT",
    CssPunctuation = 32 => "CSS_PUNCTUATION",
    LabelPunctuation = 33 => "LABEL_PUNCTUATION",
    LabelSymbol = 34 => "LABEL_SYMBOL",
    PlainString = 35 => "PLAIN_STRING",
    MarkdownString = 36 => "MARKDOWN_STRING",
    UnclosedMarkdownString = 37 => "UNCLOSED_MARKDOWN_STRING",
    Comment = 38 => "COMMENT",
    Newline = 39 => "NEWLINE",
    AccDescrBlock = 40 => "ACC_DESCR_BLOCK",
    AccTitleLine = 41 => "ACC_TITLE_LINE",
    AccDescrLine = 42 => "ACC_DESCR_LINE",
    JsonDeclarationStart = 43 => "JSON_DECLARATION_START",
    JsonObjectLiteral = 44 => "JSON_OBJECT_LITERAL",
    UnclosedJsonObjectLiteral = 45 => "UNCLOSED_JSON_OBJECT_LITERAL",
    Generalization = 46 => "GENERALIZATION",
    DependencyArrow = 47 => "DEPENDENCY_ARROW",
    StereotypeStart = 48 => "STEREOTYPE_START",
    StereotypeEnd = 49 => "STEREOTYPE_END",
    StereotypeText = 50 => "STEREOTYPE_TEXT",
    UnclosedStereotypeText = 51 => "UNCLOSED_STEREOTYPE_TEXT",
    ClassSeparator = 52 => "CLASS_SEPARATOR",
    ForwardSolid = 53 => "FORWARD_SOLID",
    BackwardSolid = 54 => "BACKWARD_SOLID",
    ForwardCircle = 55 => "FORWARD_CIRCLE",
    BackwardCircle = 56 => "BACKWARD_CIRCLE",
    ForwardCross = 57 => "FORWARD_CROSS",
    BackwardCross = 58 => "BACKWARD_CROSS",
    MarkerlessSolid = 59 => "MARKERLESS_SOLID",
    MetadataStart = 60 => "METADATA_START",
    LBrace = 61 => "LBRACE",
    RBrace = 62 => "RBRACE",
    LBracket = 63 => "LBRACKET",
    RBracket = 64 => "RBRACKET",
    LParen = 65 => "LPAREN",
    RParen = 66 => "RPAREN",
});

impl UsecaseToken {
    #[inline]
    pub const fn is_word(self) -> bool {
        let v = self as u8;
        v >= Self::Usecase as u8 && v <= Self::Identifier as u8
    }

    #[inline]
    pub const fn is_label_text(self) -> bool {
        let v = self as u8;
        v >= Self::Usecase as u8 && v <= Self::LabelSymbol as u8
    }

    #[inline]
    pub const fn is_label_item(self) -> bool {
        let v = self as u8;
        v >= Self::Usecase as u8 && v <= Self::MarkdownString as u8
    }
}
