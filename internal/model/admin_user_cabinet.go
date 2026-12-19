package model

type AdminPanelSearchResult struct {
	Found        bool   `json:"found"`
	Username     string `json:"username,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	Kind         string `json:"kind,omitempty"`
	InBot        bool   `json:"in_bot"`
	AccessClosed bool   `json:"access_closed"`
}

type AdminWebUserCabinet struct {
	Enabled     bool   `json:"enabled"`
	Path        string `json:"path"`
	Approval    string `json:"approval"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Favicon     string `json:"favicon"`
	AntiFP      bool   `json:"anti_fp"`
	TGLoginNew  bool   `json:"tg_login_new"`
	ChatSrc     string `json:"chat_src"`
	ChatAll     bool   `json:"chat_all"`
}
