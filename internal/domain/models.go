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
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Type             string    `json:"type"`
	CategoryID       *int64    `json:"category_id"`
	CategoryName     *string   `json:"category_name,omitempty"`
	SourceURL        string    `json:"source_url"`
	LogoURL          *string   `json:"logo_url,omitempty"`
	EpgChannelID     *string   `json:"epg_channel_id,omitempty"`
	Enabled          bool      `json:"enabled"`
	Status           string    `json:"status"`
	PID              *int      `json:"pid,omitempty"`
	LastError        *string   `json:"last_error,omitempty"`
	ServerID         *int64    `json:"server_id,omitempty"`
	ServerName       *string   `json:"server_name,omitempty"`
	TranscodeProfile *int64    `json:"transcode_profile_id,omitempty"`
	TranscodeName    *string   `json:"transcode_profile_name,omitempty"`
	OnDemand         bool      `json:"on_demand"`
	TVArchive        bool      `json:"tv_archive"`
	TVArchiveDays    int       `json:"tv_archive_duration"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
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
	Series    []SeriesLite `json:"series"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

type SeriesLite struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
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
	CPUPercent      float64    `json:"cpu_percent"`
	LoadAvg         float64    `json:"load_avg"`
	MemPercent      float64    `json:"mem_percent"`
	NetMbps         float64    `json:"net_mbps"`
	ActiveStreams   int        `json:"active_streams"`
	ActiveClients   int        `json:"active_clients"`
	AgentVersion    string     `json:"agent_version"`
	MaxStreams      int        `json:"max_streams"`
	Weight          int        `json:"weight"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type Subscriber struct {
	ID             int64      `json:"id"`
	Username       string     `json:"username"`
	PackageID      *int64     `json:"package_id"`
	PackageName    *string    `json:"package_name,omitempty"`
	ResellerID     *int64     `json:"reseller_id,omitempty"`
	ResellerName   *string    `json:"reseller_name,omitempty"`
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

type VOD struct {
	ID                 int64     `json:"id"`
	Name               string    `json:"name"`
	CategoryID         *int64    `json:"category_id"`
	CategoryName       *string   `json:"category_name,omitempty"`
	SourceURL          string    `json:"source_url"`
	LogoURL            string    `json:"logo_url"`
	Enabled            bool      `json:"enabled"`
	ContainerExtension string    `json:"container_extension"`
	Rating             float64   `json:"rating"`
	Rating5Based       float64   `json:"rating_5based"`
	Plot               string    `json:"plot"`
	Cast               string    `json:"cast"`
	Director           string    `json:"director"`
	Genre              string    `json:"genre"`
	ReleaseDate        string    `json:"release_date"`
	DurationSecs       int       `json:"duration_secs"`
	TmdbID             string    `json:"tmdb_id"`
	YoutubeTrailer     string    `json:"youtube_trailer"`
	BackdropURL        string    `json:"backdrop_url"`
	IsAdult            bool      `json:"is_adult"`
	AddedAt            time.Time `json:"added_at"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type Series struct {
	ID             int64     `json:"id"`
	Name           string    `json:"name"`
	CategoryID     *int64    `json:"category_id"`
	CategoryName   *string   `json:"category_name,omitempty"`
	CoverURL       string    `json:"cover_url"`
	BackdropURL    string    `json:"backdrop_url"`
	Plot           string    `json:"plot"`
	Cast           string    `json:"cast"`
	Director       string    `json:"director"`
	Genre          string    `json:"genre"`
	ReleaseDate    string    `json:"release_date"`
	Rating         float64   `json:"rating"`
	Rating5Based   float64   `json:"rating_5based"`
	YoutubeTrailer string    `json:"youtube_trailer"`
	EpisodeRunTime string    `json:"episode_run_time"`
	Enabled        bool      `json:"enabled"`
	EpisodeCount   int       `json:"episode_count"`
	SeasonCount    int       `json:"season_count"`
	Seasons        []Season  `json:"seasons,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Season struct {
	ID           int64     `json:"id"`
	SeriesID     int64     `json:"series_id"`
	SeasonNumber int       `json:"season_number"`
	Name         string    `json:"name"`
	Overview     string    `json:"overview"`
	AirDate      string    `json:"air_date"`
	CoverURL     string    `json:"cover_url"`
	CoverBigURL  string    `json:"cover_big_url"`
	Episodes     []Episode `json:"episodes,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Episode struct {
	ID                 int64     `json:"id"`
	SeriesID           int64     `json:"series_id"`
	SeasonID           *int64    `json:"season_id,omitempty"`
	SeasonNumber       int       `json:"season_number"`
	EpisodeNum         int       `json:"episode_num"`
	Title              string    `json:"title"`
	SourceURL          string    `json:"source_url"`
	ContainerExtension string    `json:"container_extension"`
	Plot               string    `json:"plot"`
	DurationSecs       int       `json:"duration_secs"`
	Rating             float64   `json:"rating"`
	LogoURL            string    `json:"logo_url"`
	Enabled            bool      `json:"enabled"`
	AddedAt            time.Time `json:"added_at"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type EPGSource struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	URL            string     `json:"url"`
	LastImportedAt *time.Time `json:"last_imported_at,omitempty"`
	LastStatus     *string    `json:"last_status,omitempty"`
	ProgrammeCount int        `json:"programme_count"`
	ChannelCount   int        `json:"channel_count"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type EPGChannel struct {
	ID             int64     `json:"id"`
	SourceID       *int64    `json:"source_id,omitempty"`
	XmltvID        string    `json:"xmltv_id"`
	DisplayName    string    `json:"display_name"`
	IconURL        string    `json:"icon_url"`
	ProgrammeCount int       `json:"programme_count"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type EPGProgramme struct {
	ID           int64     `json:"id"`
	EpgChannelID string    `json:"epg_channel_id"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	Lang         string    `json:"lang"`
	StartAt      time.Time `json:"start_at"`
	StopAt       time.Time `json:"stop_at"`
}

type Role struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Permissions []string  `json:"permissions"`
	StaffCount  int       `json:"staff_count"`
	CreatedAt   time.Time `json:"created_at"`
}

type PackageLite struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Reseller struct {
	ID         int64         `json:"id"`
	Username   string        `json:"username"`
	RoleID     int64         `json:"role_id"`
	RoleName   string        `json:"role_name"`
	ParentID   *int64        `json:"parent_id"`
	ParentName *string       `json:"parent_name,omitempty"`
	Credits    float64       `json:"credits"`
	Status     string        `json:"status"`
	Packages   []PackageLite `json:"packages"`
	CreatedAt  time.Time     `json:"created_at"`
	UpdatedAt  time.Time     `json:"updated_at"`
}

type Ticket struct {
	ID                 int64           `json:"id"`
	SubscriberID       *int64          `json:"subscriber_id"`
	SubscriberUsername *string         `json:"subscriber_username,omitempty"`
	StaffID            *int64          `json:"staff_id"`
	StaffUsername      *string         `json:"staff_username,omitempty"`
	Subject            string          `json:"subject"`
	Status             string          `json:"status"`
	Priority           string          `json:"priority"`
	MessageCount       int             `json:"message_count"`
	Messages           []TicketMessage `json:"messages,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

type TicketMessage struct {
	ID            int64     `json:"id"`
	TicketID      int64     `json:"ticket_id"`
	Sender        string    `json:"sender"`
	StaffID       *int64    `json:"staff_id,omitempty"`
	StaffUsername *string   `json:"staff_username,omitempty"`
	Body          string    `json:"body"`
	CreatedAt     time.Time `json:"created_at"`
}

type TranscodingProfile struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	VideoCodec       string    `json:"video_codec"`
	AudioCodec       string    `json:"audio_codec"`
	VideoBitrateKbps int       `json:"video_bitrate_kbps"`
	AudioBitrateKbps int       `json:"audio_bitrate_kbps"`
	Width            int       `json:"width"`
	Height           int       `json:"height"`
	Preset           string    `json:"preset"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type MAGDevice struct {
	ID                 int64      `json:"id"`
	SubscriberID       int64      `json:"subscriber_id"`
	SubscriberUsername string     `json:"subscriber_username,omitempty"`
	MAC                string     `json:"mac"`
	Model              string     `json:"model"`
	Firmware           string     `json:"firmware"`
	Status             string     `json:"status"`
	LastSeenAt         *time.Time `json:"last_seen_at,omitempty"`
	LastIP             string     `json:"last_ip"`
	LastUA             string     `json:"last_ua"`
	TokenExpiresAt     *time.Time `json:"token_expires_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type EnigmaDevice struct {
	ID                 int64      `json:"id"`
	SubscriberID       int64      `json:"subscriber_id"`
	SubscriberUsername string     `json:"subscriber_username,omitempty"`
	DeviceKey          string     `json:"device_key"`
	Name               string     `json:"name"`
	Status             string     `json:"status"`
	LastSeenAt         *time.Time `json:"last_seen_at,omitempty"`
	LastIP             string     `json:"last_ip"`
	LastUA             string     `json:"last_ua"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type BlockedEntity struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Pattern   string     `json:"pattern"`
	Reason    string     `json:"reason"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type SecurityEvent struct {
	ID           int64     `json:"id"`
	SubscriberID *int64    `json:"subscriber_id,omitempty"`
	Username     *string   `json:"username,omitempty"`
	Kind         string    `json:"kind"`
	ClientIP     string    `json:"client_ip"`
	UserAgent    string    `json:"user_agent"`
	Country      string    `json:"country"`
	ISP          string    `json:"isp"`
	StreamID     *int64    `json:"stream_id,omitempty"`
	Detail       string    `json:"detail"`
	CreatedAt    time.Time `json:"created_at"`
}
