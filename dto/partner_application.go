package dto

// PartnerApplicationGroup is one provider's quoted model group.
type PartnerApplicationGroup struct {
	Name        string   `json:"name"`
	Platform    string   `json:"platform"`
	Ratio       float64  `json:"ratio"`
	Models      []string `json:"models"`
	Description string   `json:"description"`
}

type PartnerApplicationGroupInput struct {
	Name        string   `json:"name"`
	Platform    string   `json:"platform"`
	Ratio       *float64 `json:"ratio"`
	Models      []string `json:"models"`
	Description string   `json:"description"`
}

type CreatePartnerApplicationRequest struct {
	SiteName    string                         `json:"site_name"`
	SiteURL     string                         `json:"site_url"`
	ContactType string                         `json:"contact_type"`
	Contact     string                         `json:"contact"`
	Note        string                         `json:"note"`
	Groups      []PartnerApplicationGroupInput `json:"groups"`
}

type UpdatePartnerApplicationRequest struct {
	Status    string  `json:"status"`
	AdminNote *string `json:"admin_note"`
}

type PartnerApplicationUserView struct {
	ID          int64                     `json:"id"`
	SiteName    string                    `json:"site_name"`
	SiteURL     string                    `json:"site_url"`
	ContactType string                    `json:"contact_type"`
	Contact     string                    `json:"contact"`
	Note        string                    `json:"note"`
	Groups      []PartnerApplicationGroup `json:"groups"`
	Status      string                    `json:"status"`
	CreatedAt   int64                     `json:"created_at"`
	UpdatedAt   int64                     `json:"updated_at"`
}

type PartnerApplicationAdminView struct {
	PartnerApplicationUserView
	UserID     int    `json:"user_id"`
	Username   string `json:"username"`
	AdminNote  string `json:"admin_note"`
	ReviewerID int    `json:"reviewer_id"`
	ReviewedAt int64  `json:"reviewed_at"`
}
