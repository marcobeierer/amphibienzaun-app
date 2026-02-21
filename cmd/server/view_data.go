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
}
