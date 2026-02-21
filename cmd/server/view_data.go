package main

type ViewData struct {
	Title          string
	SiteName       string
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
	TrendValue     string
	TrendSpecies   []AmphibianTrendSpeciesFilter
}

type AmphibianTrendSpeciesTotal struct {
	SpeciesID   int64
	SpeciesName string
	ReportDate  string
	Pairs       int
	Males       int
	Females     int
	Unknown     int
}

type AmphibianTrendSpeciesFilter struct {
	ID       int64
	Name     string
	Selected bool
}

type AmphibianTrendChart struct {
	Width        int
	Height       int
	PlotLeft     int
	PlotRight    int
	PlotTop      int
	PlotBottom   int
	MaxTotal     int
	TotalReports int
	TotalFound   int
	FirstDateCH  string
	LastDateCH   string
	ModeLabel    string
	Lines        []AmphibianTrendChartLine
}

type AmphibianTrendChartPoint struct {
	DateCH string
	Total  int
	X      int
	Y      int
}

type AmphibianTrendChartLine struct {
	SpeciesID      int64
	SpeciesName    string
	Color          string
	PolylinePoints string
	Points         []AmphibianTrendChartPoint
	Visible        bool
}
