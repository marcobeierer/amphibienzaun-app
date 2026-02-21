package main

type ViewData struct {
	Title          string
	SessionRole    string
	Error          string
	Message        string
	ReportSaved    bool
	NowDate        string
	NowTime        string
	Report         Report
	Reports        []Report
	DeletedReports []Report
	Species        []Species
	DeletedSpecies []Species
	Counts         map[int64]ReportSpeciesCount
	FromDate       string
	ToDate         string
	SelectedID     int64
	PendingSync    bool
	FormAction     string
	SubmitLabel    string
	ActivePath     string
	AdditionalHint string
	TrendChart     AmphibianTrendChart
	ChartMode      string
}

type AmphibianTrendTotal struct {
	ReportDate string
	Pairs      int
	Males      int
	Females    int
	Unknown    int
}

type AmphibianTrendChart struct {
	Width          int
	Height         int
	PlotLeft       int
	PlotRight      int
	PlotTop        int
	PlotBottom     int
	PolylinePoints string
	MaxTotal       int
	TotalReports   int
	TotalFound     int
	FirstDateCH    string
	LastDateCH     string
	ModeLabel      string
	Points         []AmphibianTrendChartPoint
}

type AmphibianTrendChartPoint struct {
	DateCH string
	Total  int
	X      int
	Y      int
}
