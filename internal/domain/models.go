package domain

import "time"

type StaffAccount struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	RoleID   int64  `json:"role_id"`
	RoleName string `json:"role_name"`
	Status   string `json:"status"`
}

type Category struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	ParentID  *int64    `json:"parent_id"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Stream struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Type         string    `json:"type"`
	CategoryID   *int64    `json:"category_id"`
	CategoryName *string   `json:"category_name,omitempty"`
	SourceURL    string    `json:"source_url"`
	LogoURL      *string   `json:"logo_url,omitempty"`
	EpgChannelID *string   `json:"epg_channel_id,omitempty"`
	Enabled      bool      `json:"enabled"`
	Status       string    `json:"status"`
	PID          *int      `json:"pid,omitempty"`
	LastError    *string   `json:"last_error,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type StreamLite struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
}

type Bouquet struct {
	ID        int64        `json:"id"`
	Name      string       `json:"name"`
	Items     []StreamLite `json:"items"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

type BouquetLite struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Package struct {
	ID             int64         `json:"id"`
	Name           string        `json:"name"`
	MaxConnections int           `json:"max_connections"`
	DurationDays   int           `json:"duration_days"`
	IsTrial        bool          `json:"is_trial"`
	Bouquets       []BouquetLite `json:"bouquets"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

type Server struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Host            string     `json:"host"`
	HTTPPort        int        `json:"http_port"`
	HTTPSPort       int        `json:"https_port"`
	RTMPPort        int        `json:"rtmp_port"`
	IsMain          bool       `json:"is_main"`
	Status          string     `json:"status"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type Subscriber struct {
	ID             int64      `json:"id"`
	Username       string     `json:"username"`
	PackageID      *int64     `json:"package_id"`
	PackageName    *string    `json:"package_name,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	MaxConnections int        `json:"max_connections"`
	Active         bool       `json:"active"`
	PlayToken      string     `json:"play_token"`
	Notes          *string    `json:"notes,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type Session struct {
	ID           int64     `json:"id"`
	SubscriberID int64     `json:"subscriber_id"`
	Username     string    `json:"username"`
	StreamID     *int64    `json:"stream_id"`
	StreamName   *string   `json:"stream_name,omitempty"`
	ClientIP     string    `json:"client_ip"`
	UserAgent    string    `json:"user_agent"`
	Container    string    `json:"container"`
	StartedAt    time.Time `json:"started_at"`
	LastSeenAt   time.Time `json:"last_seen_at"`
}
