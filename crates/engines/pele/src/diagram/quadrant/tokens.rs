crate::diagram::common::define_named_token!(pub enum QuadrantToken {
    End => "$end",
    Error => "INVALID",
    Newline => "NEWLINE",
    Title => "title",
    TitleValue => "title_value",
    AccTitle => "acc_title",
    AccTitleValue => "acc_title_value",
    AccDescr => "acc_descr",
    AccDescrValue => "acc_descr_value",
    AccDescrMultilineValue => "acc_descr_multiline_value",
    XAxis => "X-AXIS",
    YAxis => "Y-AXIS",
    Delimiter => "AXIS-TEXT-DELIMITER",
    Quadrant1 => "QUADRANT_1",
    Quadrant2 => "QUADRANT_2",
    Quadrant3 => "QUADRANT_3",
    Quadrant4 => "QUADRANT_4",
    ClassDef => "CLASSDEF",
    MdStr => "MD_STR",
    Str => "STR",
    ClassName => "class_name",
    PointStart => "point_start",
    PointX => "point_x",
    PointY => "point_y",
    Quadrant => "QUADRANT",
    Alpha => "ALPHA",
    UnicodeText => "UNICODE_TEXT",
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
    Space => "SPACE",
    Semi => "SEMI",
    Punctuation => "PUNCTUATION",
    Eof => "EOF",
});

impl QuadrantToken {
    pub const fn is_word(self) -> bool {
        matches!(
            self,
            Self::Punctuation
                | Self::Amp
                | Self::Num
                | Self::Alpha
                | Self::Comma
                | Self::Plus
                | Self::Equals
                | Self::Mult
                | Self::Dot
                | Self::Brkt
                | Self::Underscore
                | Self::UnicodeText
        )
    }

    pub const fn is_id(self) -> bool {
        matches!(
            self,
            Self::Alpha | Self::Num | Self::Minus | Self::Comma | Self::Colon | Self::Amp | Self::Brkt | Self::Mult | Self::UnicodeText
        )
    }

    pub const fn is_style(self) -> bool {
        matches!(self, Self::Alpha | Self::Num | Self::Colon | Self::Space | Self::Brkt | Self::Minus)
    }

    pub const fn is_eol(self) -> bool {
        matches!(self, Self::Newline | Self::Semi | Self::Eof)
    }

    pub const fn is_text(self) -> bool {
        matches!(self, Self::Str | Self::MdStr) || self.is_word()
    }
}
