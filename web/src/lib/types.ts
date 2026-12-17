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
