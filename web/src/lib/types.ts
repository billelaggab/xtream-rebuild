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
  type: "live" | "vod" | "series";
  parent_id: number | null;
  sort_order: number;
};

export type Stream = {
  id: number;
  name: string;
  type: "live" | "vod" | "series";
  category_id: number | null;
  category_name?: string;
  source_url: string;
  logo_url?: string;
  epg_channel_id?: string;
  enabled: boolean;
  status: string;
  pid?: number;
  last_error?: string;
};

export type StreamLite = {
  id: number;
  name: string;
  type: string;
  enabled: boolean;
};

export type Bouquet = {
  id: number;
  name: string;
  items: StreamLite[];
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
