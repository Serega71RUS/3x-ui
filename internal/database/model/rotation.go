package model

// RotationState stores bounded, per-balancer data separately from the settings cache.
type RotationState struct {
	Balancer string `gorm:"primaryKey;size:256"`
	History  string
	Traffic  string
}
