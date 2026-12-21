package model

type AdminAuditEntry struct {
	ID        string `json:"id"`
	ActorID   string `json:"actor_id"`
	Source    string `json:"source"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	Status    int    `json:"status"`
	CreatedAt string `json:"created_at"`
	// Actor — кто действовал, с именем; пусто — имя не прочиталось.
	Actor *AdminUserRef `json:"actor,omitempty"`
}
