package main

import "time"

type Session struct {
	ID        string
	Role      string
	CreatedAt time.Time
	ExpiresAt time.Time
}
