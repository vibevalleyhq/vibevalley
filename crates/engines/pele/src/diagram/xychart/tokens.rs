crate::diagram::common::define_named_token!(pub enum XyToken {
    End => "$end",
    Error => "INVALID",
    Newline => "NEWLINE",
    Title => "title",
    AccTitle => "acc_title",
    AccTitleValue => "acc_title_value",
    AccDescr => "acc_descr",
    AccDescrValue => "acc_descr_value",
    AccDescrMultilineValue => "acc_descr_multiline_value",
    XyChart => "XYCHART",
    ChartOrientation => "CHART_ORIENTATION",
    XAxis => "X_AXIS",
    YAxis => "Y_AXIS",
    ArrowDelimiter => "ARROW_DELIMITER",
    Line => "LINE",
    Bar => "BAR",
    NumberWithDecimal => "NUMBER_WITH_DECIMAL",
    SquareBracesStart => "SQUARE_BRACES_START",
    SquareBracesEnd => "SQUARE_BRACES_END",
    Str => "STR",
    Alpha => "ALPHA",
    Colon => "COLON",
    Plus => "PLUS",
    Comma => "COMMA",
    Equals => "EQUALS",
    Mult => "MULT",
    Brkt => "BRKT",
    Underscore => "UNDERSCORE",
    Dot => "DOT",
    Amp => "AMP",
    Minus => "MINUS",
    Num => "NUM",
    Semi => "SEMI",
    Eof => "EOF",
});

impl XyToken {
    pub const fn is_word(self) -> bool {
        matches!(
            self,
            Self::Amp | Self::Num | Self::Alpha | Self::Plus | Self::Equals | Self::Mult | Self::Dot | Self::Brkt | Self::Minus | Self::Underscore
        )
    }

    pub const fn is_eol(self) -> bool {
        matches!(self, Self::Newline | Self::Semi | Self::Eof)
    }

    pub const fn is_text(self) -> bool {
        matches!(self, Self::Str) || self.is_word()
    }
}
