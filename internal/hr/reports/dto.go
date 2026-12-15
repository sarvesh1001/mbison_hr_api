package reports

import "github.com/google/uuid"

type DailyFilter struct {
	Date           string
	DepartmentID   *uuid.UUID
	WorkLocationID *int64
	Status         string
}

type MusterFilter struct {
	Month          string
	DepartmentID   *uuid.UUID
	WorkLocationID *int64
}