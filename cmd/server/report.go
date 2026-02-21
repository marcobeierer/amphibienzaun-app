package main

import "time"

type Report struct {
	ID               int64
	ReportDate       string
	ReportTime       string
	Period           string
	ReporterName     string
	OtherSpeciesText string
	Notes            string
	CreatedAt        string
	UpdatedAt        string
	DeletedAt        string
}

func (qq Report) DateCH() string {
	t, err := time.Parse("2006-01-02", qq.ReportDate)
	if err != nil {
		return qq.ReportDate
	}
	return t.Format("02.01.2006")
}
