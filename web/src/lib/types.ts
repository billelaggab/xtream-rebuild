export type AuthUser = {
  id: number;
  username: string;
  role_id: number;
  role_name: string;
  permissions: string[];
};

export type LoginResponse = {
  token: string;
  csrf_token: string;
  expires_at: string;
  user: AuthUser;
};

export type MeResponse = {
  user: AuthUser;
  csrf_token: string;
};

export type DashboardStats = {
  streams: number;
  subscribers: number;
  servers_online: number;
  active_sessions: number;
};

export type Category = {
  id: number;
  name: string;
  type: "live" | "vod" | "series" | "radio";
  parent_id: number | null;
  sort_order: number;
};

export type Stream = {
  id: number;
  name: string;
  type: "live" | "vod" | "radio";
  category_id: number | null;
  category_name?: string;
  source_url: string;
  logo_url?: string;
  epg_channel_id?: string;
  enabled: boolean;
  status: string;
  pid?: number;
  last_error?: string;
  server_id?: number | null;
  server_name?: string;
  transcode_profile_id?: number | null;
  transcode_profile_name?: string;
  on_demand: boolean;
  tv_archive: boolean;
  tv_archive_duration: number;
};

export type StreamLite = {
  id: number;
  name: string;
  type: string;
  enabled: boolean;
};

export type SeriesLite = {
  id: number;
  name: string;
  enabled: boolean;
};

export type Bouquet = {
  id: number;
  name: string;
  items: StreamLite[];
  series: SeriesLite[];
};

export type BouquetLite = { id: number; name: string };

export type Package = {
  id: number;
  name: string;
  max_connections: number;
  duration_days: number;
  is_trial: boolean;
  bouquets: BouquetLite[];
};

export type Server = {
  id: number;
  name: string;
  host: string;
  http_port: number;
  https_port: number;
  rtmp_port: number;
  is_main: boolean;
  status: string;
  cpu_percent: number;
  load_avg: number;
  mem_percent: number;
  net_mbps: number;
  active_streams: number;
  active_clients: number;
  agent_version: string;
  max_streams: number;
  weight: number;
  last_heartbeat_at?: string;
};

export type ServerTestResult = {
  server_id: number;
  status: string;
  reachable: boolean;
  tcp_reachable: boolean;
  heartbeat_age_seconds: number | null;
  last_heartbeat_at?: string;
};

export type Subscriber = {
  id: number;
  username: string;
  package_id: number | null;
  package_name?: string;
  expires_at?: string;
  max_connections: number;
  active: boolean;
  play_token: string;
  notes?: string;
};

export type MediaRoot = {
  key: string;
  label: string;
  path: string;
};

export type MediaEntry = {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mod_time: string;
  extension?: string;
  source_url?: string;
};

export type MediaListing = {
  root: string;
  path: string;
  entries: MediaEntry[];
  truncated: boolean;
};

export type VOD = {
  id: number;
  name: string;
  category_id: number | null;
  category_name?: string;
  source_url: string;
  logo_url: string;
  enabled: boolean;
  container_extension: string;
  rating: number;
  rating_5based: number;
  plot: string;
  cast: string;
  director: string;
  genre: string;
  release_date: string;
  duration_secs: number;
  tmdb_id: string;
  youtube_trailer: string;
  backdrop_url: string;
  is_adult: boolean;
  added_at: string;
};

export type Episode = {
  id: number;
  series_id: number;
  season_id?: number | null;
  season_number: number;
  episode_num: number;
  title: string;
  source_url: string;
  container_extension: string;
  plot: string;
  duration_secs: number;
  rating: number;
  logo_url: string;
  enabled: boolean;
  added_at: string;
};

export type Season = {
  id: number;
  series_id: number;
  season_number: number;
  name: string;
  overview: string;
  air_date: string;
  cover_url: string;
  cover_big_url: string;
  episodes?: Episode[];
};

export type Series = {
  id: number;
  name: string;
  category_id: number | null;
  category_name?: string;
  cover_url: string;
  backdrop_url: string;
  plot: string;
  cast: string;
  director: string;
  genre: string;
  release_date: string;
  rating: number;
  rating_5based: number;
  youtube_trailer: string;
  episode_run_time: string;
  enabled: boolean;
  episode_count: number;
  season_count: number;
  seasons?: Season[];
};

export type RadioTrack = {
  id: number;
  stream_id: number;
  position: number;
  title: string;
  source_url: string;
  created_at: string;
};

export type RadioStation = {
  id: number;
  name: string;
  category_id: number | null;
  category_name?: string;
  logo_url: string;
  source_url: string;
  enabled: boolean;
  status: string;
  pid?: number;
  last_error?: string;
  on_demand: boolean;
  track_count: number;
  created_at: string;
  updated_at: string;
  tracks?: RadioTrack[];
};

export type EPGSource = {
  id: number;
  name: string;
  url: string;
  last_imported_at?: string;
  last_status?: string;
  programme_count: number;
  channel_count: number;
};

export type EPGChannel = {
  id: number;
  source_id?: number;
  xmltv_id: string;
  display_name: string;
  icon_url: string;
  programme_count: number;
};

export type EPGProgramme = {
  id: number;
  epg_channel_id: string;
  title: string;
  description: string;
  lang: string;
  start_at: string;
  stop_at: string;
};

export type Role = {
  id: number;
  name: string;
  permissions: string[];
  staff_count: number;
};

export type PackageLite = { id: number; name: string };

export type Reseller = {
  id: number;
  username: string;
  role_id: number;
  role_name: string;
  parent_id?: number | null;
  parent_name?: string;
  credits: number;
  status: string;
  packages: PackageLite[];
};

export type TicketMessage = {
  id: number;
  ticket_id: number;
  sender: string;
  staff_id?: number | null;
  staff_username?: string;
  body: string;
  created_at: string;
};

export type Ticket = {
  id: number;
  subscriber_id?: number | null;
  subscriber_username?: string;
  staff_id?: number | null;
  staff_username?: string;
  subject: string;
  status: string;
  priority: string;
  message_count: number;
  messages?: TicketMessage[];
  created_at: string;
  updated_at: string;
};

export type ActiveSession = {
  id: number;
  subscriber_id: number;
  username: string;
  stream_id: number | null;
  stream_name?: string;
  client_ip: string;
  user_agent: string;
  container: string;
  started_at: string;
  last_seen_at: string;
};

export type TranscodingProfile = {
  id: number;
  name: string;
  video_codec: string;
  audio_codec: string;
  video_bitrate_kbps: number;
  audio_bitrate_kbps: number;
  width: number;
  height: number;
  preset: string;
  created_at: string;
  updated_at: string;
};

export type MAGDevice = {
  id: number;
  subscriber_id: number;
  subscriber_username?: string;
  mac: string;
  model: string;
  firmware: string;
  status: "active" | "disabled";
  last_seen_at?: string;
  last_ip: string;
  last_ua: string;
  token_expires_at?: string;
  created_at: string;
  updated_at: string;
};

export type EnigmaDevice = {
  id: number;
  subscriber_id: number;
  subscriber_username?: string;
  device_key: string;
  name: string;
  status: "active" | "disabled";
  last_seen_at?: string;
  last_ip: string;
  last_ua: string;
  created_at: string;
  updated_at: string;
};

export type BlockedEntity = {
  id: number;
  kind: "ip" | "ua";
  pattern: string;
  reason: string;
  expires_at?: string;
  created_at: string;
};

export type SecurityEvent = {
  id: number;
  subscriber_id?: number;
  username?: string;
  kind: string;
  client_ip: string;
  user_agent: string;
  country: string;
  isp: string;
  stream_id?: number;
  detail: string;
  created_at: string;
};

export type SecuritySummary = {
  events_by_kind: Record<string, number>;
  last_24h: Record<string, number>;
  blocked_total: number;
  blocked_ip: number;
  blocked_ua: number;
  anti_share: { enabled: boolean; max_ips: number; hits_total: number };
  flood: { limit_per_minute: number; blocks_total: number };
  auth_failures_total: number;
};

export type HealthInstance = {
  id: number;
  stream_id: number;
  stream_name: string;
  server_id: number;
  server_name: string;
  status: string;
  pid?: number;
  last_error?: string;
  restart_count: number;
  bitrate_kbps: number;
  started_at?: string;
  last_heartbeat_at?: string;
  updated_at: string;
};

export type HealthResponse = {
  version: string;
  generated_at: string;
  uptime_seconds: number;
  servers: Server[];
  servers_total: number;
  servers_online: number;
  streams: { live: number; live_enabled: number; vod: number; series: number };
  instances: HealthInstance[];
  instance_counts: Record<string, number>;
  active_sessions: number;
  security: SecuritySummary;
};
