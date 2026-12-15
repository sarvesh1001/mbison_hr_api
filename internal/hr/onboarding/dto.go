package onboarding

type ActivateRequest struct {
	CompanyName     string `json:"company_name"`
	CompanySlug     string `json:"company_slug"`
	PlanCode        string `json:"plan_code"` // default "hr_growth"
	Timezone        string `json:"timezone"`  // default "Asia/Kolkata"
	DefaultSiteName string `json:"default_site_name"`
}

type UpdateCompanyProfileRequest struct {
	Name     *string `json:"name,omitempty"`
	Timezone *string `json:"timezone,omitempty"`
}

// RequestMeta carries HTTP request context into service mutations for audit logging.
type RequestMeta struct {
	IPAddress string
	UserAgent string
}