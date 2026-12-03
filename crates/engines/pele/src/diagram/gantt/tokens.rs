crate::diagram::common::define_named_token!(pub enum GanttToken {
    End => "1",
    Error => "INVALID",
    OpenDirective => "open_directive",
    AccTitle => "acc_title",
    AccTitleValue => "acc_title_value",
    AccDescr => "acc_descr",
    AccDescrValue => "acc_descr_value",
    AccDescrMultilineValue => "acc_descr_multiline_value",
    Nl => "NL",
    Href => "href",
    CallbackName => "callbackname",
    CallbackArgs => "callbackargs",
    Click => "click",
    Gantt => "gantt",
    DateFormat => "dateFormat",
    InclusiveEndDates => "inclusiveEndDates",
    TopAxis => "topAxis",
    AxisFormat => "axisFormat",
    TickInterval => "tickInterval",
    Includes => "includes",
    Excludes => "excludes",
    TodayMarker => "todayMarker",
    WeekdayMonday => "weekday_monday",
    WeekdayTuesday => "weekday_tuesday",
    WeekdayWednesday => "weekday_wednesday",
    WeekdayThursday => "weekday_thursday",
    WeekdayFriday => "weekday_friday",
    WeekdaySaturday => "weekday_saturday",
    WeekdaySunday => "weekday_sunday",
    WeekendFriday => "weekend_friday",
    WeekendSaturday => "weekend_saturday",
    Date => "date",
    Title => "title",
    AccDescription => "accDescription",
    Section => "section",
    TaskTxt => "taskTxt",
    TaskData => "taskData",
    Colon => ":",
    Eof => "EOF",
});

impl GanttToken {
    pub const fn starts_line(self) -> bool {
        matches!(
            self,
            Self::Eof
                | Self::Nl
                | Self::WeekdayMonday
                | Self::WeekdayTuesday
                | Self::WeekdayWednesday
                | Self::WeekdayThursday
                | Self::WeekdayFriday
                | Self::WeekdaySaturday
                | Self::WeekdaySunday
                | Self::WeekendFriday
                | Self::WeekendSaturday
                | Self::DateFormat
                | Self::InclusiveEndDates
                | Self::TopAxis
                | Self::AxisFormat
                | Self::TickInterval
                | Self::Excludes
                | Self::Includes
                | Self::TodayMarker
                | Self::Title
                | Self::AccTitle
                | Self::AccDescr
                | Self::AccDescrMultilineValue
                | Self::Section
                | Self::TaskTxt
                | Self::Click
        )
    }
}
