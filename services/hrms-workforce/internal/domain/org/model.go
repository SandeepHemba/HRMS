// Package org is the domain of the company-scoped masters: departments, designations,
// locations and shifts. It holds the models, validation rules and the repository
// contracts; it knows nothing about SQL, pgx or HTTP.
package org

import "github.com/google/uuid"

// DepartmentInput is the create/update payload for a department.
type DepartmentInput struct {
	Code     string     `json:"code" binding:"required,max=20"`
	Name     string     `json:"name" binding:"required,max=120"`
	ParentID *uuid.UUID `json:"parent_id"`
	Active   *bool      `json:"active"`
}

// Department is a stored department.
type Department struct {
	ID       uuid.UUID  `json:"id"`
	Code     string     `json:"code"`
	Name     string     `json:"name"`
	ParentID *uuid.UUID `json:"parent_id,omitempty"`
	Active   bool       `json:"active"`
}

// DesignationInput is the create/update payload for a designation.
type DesignationInput struct {
	Code     string `json:"code" binding:"required,max=20"`
	Name     string `json:"name" binding:"required,max=120"`
	IDPrefix string `json:"id_prefix" binding:"required,max=6"`
	Active   *bool  `json:"active"`
}

// Designation is a stored designation.
type Designation struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	IDPrefix string    `json:"id_prefix"`
	Active   bool      `json:"active"`
}

// LocationInput is the create/update payload for a location.
type LocationInput struct {
	Code       string `json:"code" binding:"required,max=20"`
	Name       string `json:"name" binding:"required,max=120"`
	Address    string `json:"address" binding:"max=500"`
	CaptureGPS bool   `json:"capture_gps"`
	Active     *bool  `json:"active"`
}

// Location is a stored location.
type Location struct {
	ID         uuid.UUID `json:"id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Address    string    `json:"address"`
	CaptureGPS bool      `json:"capture_gps"`
	Active     bool      `json:"active"`
}

// ShiftInput is the create/update payload for a shift.
type ShiftInput struct {
	Code       string `json:"code" binding:"required,max=20"`
	Name       string `json:"name" binding:"required,max=120"`
	StartTime  string `json:"start_time" binding:"required"` // HH:MM, company local time
	EndTime    string `json:"end_time" binding:"required"`
	GraceInMin *int   `json:"grace_in_min"`
	HalfDayMin *int   `json:"half_day_min"`
	FullDayMin *int   `json:"full_day_min"`
	WeeklyOff  []int  `json:"weekly_off"` // 0=Sunday .. 6=Saturday; omitted => [0]
	Active     *bool  `json:"active"`
}

// Shift is a stored shift.
type Shift struct {
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	StartTime   string    `json:"start_time"`
	EndTime     string    `json:"end_time"`
	IsOvernight bool      `json:"is_overnight"`
	GraceInMin  int       `json:"grace_in_min"`
	HalfDayMin  int       `json:"half_day_min"`
	FullDayMin  int       `json:"full_day_min"`
	WeeklyOff   []int     `json:"weekly_off"`
	Active      bool      `json:"active"`
}

// ShiftSpec is a validated shift ready to be stored (clock times are "HH:MM").
type ShiftSpec struct {
	Start, End string
	Grace      int32
	Half, Full int32
	WeeklyOff  []int
}
