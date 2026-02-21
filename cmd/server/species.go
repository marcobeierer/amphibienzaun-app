package main

type Species struct {
	ID             int64
	Name           string
	Active         bool
	CollectPairs   bool
	CollectMales   bool
	CollectFemales bool
	CollectUnknown bool
	SortOrder      int
	DeletedAt      string
}
