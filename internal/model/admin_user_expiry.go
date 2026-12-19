package model

type AdminUserExpiryPreview struct {
	Ref    string `json:"ref"`
	Expiry string `json:"expiry"`
}

type AdminUserExpiryResult struct {
	LocalSynced  bool `json:"local_synced"`
	AddSubSynced bool `json:"add_sub_synced"`
}
