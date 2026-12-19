export type EscalationStatus = 'UNRESOLVED' | 'IN_PROGRESS' | 'RESOLVED';
export type EscalationUrgency = 'LOW' | 'NORMAL' | 'HIGH' | 'CRITICAL';
export type EscalationReason =
  | 'UNSUPPORTED_REQUEST'
  | 'SENSITIVE_ACTION'
  | 'COMPLEX_CASE'
  | 'LOW_CONFIDENCE'
  | 'CUSTOMER_FRUSTRATION';

export interface EscalationRecord {
  escalation_id: string;
  call_id: string;
  turn_index: number | null;
  escalated_at: string;
  department: string;
  reason_category: EscalationReason;
  urgency: EscalationUrgency;
  recognized_intent: string | null;
  unresolved_query: string;
  context_summary: string;
  caller_confirmed: boolean;
  verified_cif_id: string | null;
  verified_customer_name: string | null;
  resolution_status: EscalationStatus;
  resolution_notes: string | null;
  resolved_at: string | null;
  resolved_by: string | null;
  call_status?: string;
  transport?: string;
  call_started_at?: string;
  call_ended_at?: string | null;
  call_duration_s?: number | null;
  turn_count?: number;
  tool_call_count?: number;
  error_count?: number;
  barge_in_count?: number;
  friction_score?: number;
  end_reason?: string | null;
}

export interface FrictionJourney {
  call_id: string;
  status: string;
  transport: string;
  started_at: string;
  ended_at: string | null;
  duration_s: number | null;
  verified_cif_id: string | null;
  verified_customer_name: string | null;
  primary_intent: string | null;
  turn_count: number;
  tool_call_count: number;
  barge_in_count: number;
  error_count: number;
  confirmation_count: number;
  escalated: boolean;
  escalation_department: string | null;
  escalation_reason: string | null;
  escalated_at: string | null;
  latest_escalation_id: string | null;
  unresolved_query: string | null;
  failed_tool_count: number;
  slow_turn_count: number;
  end_reason: string | null;
  outcome: string;
  friction_score: number;
  friction_reasons: string[];
}

export interface AuditAnalytics {
  overview: {
    total_calls: number;
    resolved_by_agent_calls: number;
    escalated_calls: number;
    escalation_rate_pct: number;
    unresolved_count: number;
    in_progress_count: number;
    resolved_escalation_count: number;
    avg_friction_score: number | null;
  };
  unresolved_needs: {
    by_department: Array<{
      department: string;
      total: number;
      unresolved: number;
      in_progress: number;
      resolved: number;
    }>;
    by_reason: Array<{
      reason_category: string;
      total: number;
      unresolved: number;
    }>;
    top_unresolved_queries: EscalationRecord[];
  };
  high_friction_journeys: FrictionJourney[];
  tool_friction: Array<{
    tool_name: string;
    calls: number;
    failed_calls: number;
    avg_latency_ms: number | null;
    sample_error: string | null;
    failure_rate_pct: number;
  }>;
  outcomes: Record<string, number>;
}

export interface AuditSummary {
  calls: {
    total: number;
    active: number;
    ended: number;
    verified: number;
    escalated?: number;
    avg_duration_s: number | null;
    total_turns: number;
    total_barge_ins: number;
    total_errors: number;
  };
  latency_ms: {
    avg_e2e_ms: number | null;
    p50_e2e_ms: number | null;
    p95_e2e_ms: number | null;
    avg_llm_ttfb_ms: number | null;
    avg_tts_ttfb_ms: number | null;
    avg_tts_ttfa_ms: number | null;
  };
  languages: Record<string, number>;
  tools: {
    total_calls: number;
    success_rate_pct: number;
    by_tool: Array<{
      tool_name: string;
      calls: number;
      success_count: number;
      avg_latency_ms: number | null;
    }>;
  };
  escalations?: {
    total: number;
    unresolved: number;
    in_progress: number;
    resolved: number;
    escalation_rate_pct: number;
    high_friction_calls: number;
  };
}

export interface AuditCall {
  call_id: string;
  status: 'active' | 'ended';
  transport: 'webrtc' | 'websocket';
  started_at: string;
  ended_at: string | null;
  duration_s: number | null;
  requested_language: string | null;
  requested_voice: string | null;
  stt_model: string;
  llm_model: string;
  tts_model: string;
  verified_cif_id: string | null;
  verified_customer_name: string | null;
  barge_in_count: number;
  turn_count: number;
  tool_call_count: number;
  error_count: number;
  end_reason: string | null;
  escalated?: number | boolean;
  escalation_count?: number;
  latest_escalation_id?: string | null;
  escalated_at?: string | null;
  escalation_department?: string | null;
  primary_intent?: string | null;
  confirmation_count?: number;
  friction_score?: number | null;
  outcome?: string | null;
}

export interface AuditTurn {
  id: number;
  call_id: string;
  turn_index: number;
  started_at: string;
  user_text: string | null;
  bot_text: string | null;
  stt_language: string | null;
  tts_mode: string | null;
  tts_voice: string | null;
  recognized_intent?: string | null;
  interrupted: number;
  llm_ttfb_ms: number | null;
  tts_ttfb_ms: number | null;
  tts_ttfa_ms: number | null;
  turn_e2e_ms: number | null;
  stt_audio_s: number | null;
  tts_chars: number | null;
  prompt_tokens: number | null;
  completion_tokens: number | null;
  cache_read_tokens: number | null;
  reasoning_tokens: number | null;
}

export interface AuditToolCall {
  id: number;
  call_id: string;
  tool_name: string;
  arguments?: Record<string, unknown>;
  status_code: number | null;
  success: number;
  latency_ms: number | null;
  outcome: string | null;
  error_msg: string | null;
  created_at: string;
  verified_cif_id?: string | null;
  verified_customer_name?: string | null;
  transport?: string;
}

export interface AuditEvent {
  id: number;
  call_id: string;
  event_type: string;
  severity: 'info' | 'warning' | 'error';
  message: string | null;
  metadata?: Record<string, unknown>;
  created_at: string;
}

export interface AuditCallDetail {
  call: AuditCall;
  turns: AuditTurn[];
  tool_calls: AuditToolCall[];
  events: AuditEvent[];
  escalations?: EscalationRecord[];
}
