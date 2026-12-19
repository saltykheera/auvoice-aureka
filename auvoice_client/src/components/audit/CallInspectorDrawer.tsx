'use client';

import { useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Clock,
  Code2,
  MessageSquare,
  Wrench,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Bubble, BubbleContent } from '@/components/ui/bubble';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Message,
  MessageContent,
} from '@/components/ui/message';
import {
  MessageScroller,
  MessageScrollerButton,
  MessageScrollerContent,
  MessageScrollerItem,
  MessageScrollerProvider,
  MessageScrollerViewport,
} from '@/components/ui/message-scroller';
import { Separator } from '@/components/ui/separator';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  Trace,
  TraceCollapsible,
  TraceCollapsibleContent,
  TraceCollapsibleTrigger,
  TraceDescription,
  TraceIcon,
  TraceLine,
  TraceTitle,
} from '@/components/ui/trace';
import {
  AuditCallDetail,
  AuditEvent,
  AuditToolCall,
  AuditTurn,
  EscalationRecord,
} from '@/types/telemetry';
import { cn } from '@/lib/utils';

interface CallInspectorDrawerProps {
  callId: string | null;
  baseUrl: string;
  headers: Record<string, string>;
  onClose: () => void;
}

function fmtMs(val: number | null | undefined) {
  return val != null ? `${Math.round(val)} ms` : '—';
}

function fmtTime(iso: string) {
  try {
    return new Date(iso).toLocaleTimeString([], {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
  } catch {
    return iso;
  }
}

function toMs(iso: string) {
  const t = Date.parse(iso);
  return Number.isNaN(t) ? 0 : t;
}

function TurnChainOfThought({
  tools,
  events,
}: {
  tools: AuditToolCall[];
  events: AuditEvent[];
}) {
  const totalSteps = tools.length + events.length;
  if (totalSteps === 0) return null;

  const hasError = tools.some((t) => t.success !== 1);
  const summaryLabel =
    totalSteps === 1
      ? tools[0]
        ? `Ran ${tools[0].tool_name}`
        : events[0]?.event_type === 'customer_verified'
          ? 'Verified customer'
          : events[0]?.event_type === 'confirmation'
            ? 'Customer confirmed'
            : 'Switched language'
      : `Completed in ${totalSteps} steps`;

  return (
    <Trace className="py-1">
      <TraceCollapsible defaultOpen={false}>
        <TraceCollapsibleTrigger>
          <TraceLine status={hasError ? 'error' : undefined}>
            <TraceIcon>
              {hasError ? <AlertCircle /> : <CheckCircle2 />}
            </TraceIcon>
            <TraceTitle className="text-[13px] font-medium">
              {summaryLabel}
            </TraceTitle>
          </TraceLine>
        </TraceCollapsibleTrigger>

        <TraceCollapsibleContent>
          <Trace>
            {tools.map((tc) => (
              <TraceCollapsible key={tc.id}>
                <TraceCollapsibleTrigger>
                  <TraceLine status={tc.success !== 1 ? 'error' : undefined}>
                    <TraceIcon>
                      <Wrench />
                    </TraceIcon>
                    <TraceTitle className="font-mono text-xs">
                      {tc.tool_name}
                    </TraceTitle>
                    <TraceDescription className="text-[11px]">
                      {fmtMs(tc.latency_ms)} • {fmtTime(tc.created_at)}
                    </TraceDescription>
                  </TraceLine>
                </TraceCollapsibleTrigger>
                <TraceCollapsibleContent>
                  <div className="space-y-2 text-xs">
                    {tc.outcome && (
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Badge variant="secondary" className="font-mono text-[11px]">
                          {tc.outcome}
                        </Badge>
                      </div>
                    )}
                    {tc.error_msg && (
                      <p className="text-destructive">{tc.error_msg}</p>
                    )}
                    {tc.arguments && (
                      <pre className="overflow-x-auto whitespace-pre-wrap break-words rounded-lg border bg-muted/40 p-2.5 font-mono text-[11px] leading-relaxed text-foreground">
                        {JSON.stringify(tc.arguments, null, 2)}
                      </pre>
                    )}
                  </div>
                </TraceCollapsibleContent>
              </TraceCollapsible>
            ))}

            {events.map((ev) => {
              const entries = ev.metadata ? Object.entries(ev.metadata) : [];
              return (
                <TraceLine key={ev.id}>
                  <TraceIcon>
                    <Code2 />
                  </TraceIcon>
                  <TraceTitle className="text-xs">
                    {ev.event_type === 'customer_verified'
                      ? 'Customer Verified'
                      : ev.event_type === 'language_switched'
                        ? 'Language Switched'
                        : ev.event_type === 'confirmation'
                          ? 'Confirmation'
                          : ev.event_type}
                  </TraceTitle>
                  {entries.length > 0 && (
                    <TraceDescription className="font-mono text-[11px]">
                      {entries.map(([k, v]) => `${k}: ${String(v)}`).join(' • ')}
                    </TraceDescription>
                  )}
                </TraceLine>
              );
            })}
          </Trace>
        </TraceCollapsibleContent>
      </TraceCollapsible>
    </Trace>
  );
}

function EscalationMarkerCard({ esc }: { esc: EscalationRecord }) {
  return (
    <Card className="border-red-200 bg-red-50/50 py-3.5 shadow-none">
      <CardHeader className="px-4 py-0">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <AlertTriangle className="h-4 w-4 text-red-600" />
            <CardTitle className="text-xs font-semibold text-red-900">
              Escalated to {esc.department}
              {esc.turn_index != null ? ` • Turn #${esc.turn_index}` : ''}
            </CardTitle>
          </div>
          <div className="flex items-center gap-1.5">
            <Badge
              variant="outline"
              className="border-red-200 bg-white text-[10px] text-red-700"
            >
              {esc.urgency}
            </Badge>
            <Badge
              variant={
                esc.resolution_status === 'RESOLVED' ? 'secondary' : 'destructive'
              }
              className="text-[10px]"
            >
              {esc.resolution_status}
            </Badge>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-1.5 px-4 pt-2 text-xs text-red-950">
        <p className="font-medium">{esc.unresolved_query}</p>
        {esc.context_summary && (
          <p className="text-[11px] leading-relaxed text-red-900/80">
            {esc.context_summary}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-2 pt-1 text-[11px] text-red-800/80">
          <span>Reason: {esc.reason_category}</span>
          <span>•</span>
          <span>{fmtTime(esc.escalated_at)}</span>
          <span>•</span>
          <span>
            {esc.caller_confirmed ? 'Caller confirmed' : 'Unconfirmed'}
          </span>
        </div>
      </CardContent>
    </Card>
  );
}

export function CallInspectorDrawer({
  callId,
  baseUrl,
  headers,
  onClose,
}: CallInspectorDrawerProps) {
  const [detail, setDetail] = useState<AuditCallDetail | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!callId) {
      setDetail(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);

    fetch(`${baseUrl}/api/audit/calls/${encodeURIComponent(callId)}`, { headers })
      .then(async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const json = await res.json();
        if (!json.success) throw new Error(json.detail || 'Failed to load call');
        if (!cancelled) setDetail(json.data);
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Failed to load call');
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [callId, baseUrl, headers]);

  const turnBuckets = useMemo(() => {
    if (!detail) {
      return {
        preTools: [] as AuditToolCall[],
        preEscalations: [] as EscalationRecord[],
        byTurn: new Map<
          number,
          {
            tools: AuditToolCall[];
            events: AuditEvent[];
            escalations: EscalationRecord[];
          }
        >(),
      };
    }

    const turns = [...detail.turns].sort((a, b) => a.turn_index - b.turn_index);
    const byTurn = new Map<
      number,
      {
        tools: AuditToolCall[];
        events: AuditEvent[];
        escalations: EscalationRecord[];
      }
    >();
    for (const t of turns) {
      byTurn.set(t.id, { tools: [], events: [], escalations: [] });
    }

    const preTools: AuditToolCall[] = [];
    const preEscalations: EscalationRecord[] = [];
    const findTurnForTime = (iso: string): AuditTurn | null => {
      const ts = toMs(iso);
      let matched: AuditTurn | null = null;
      for (const t of turns) {
        if (toMs(t.started_at) <= ts) {
          matched = t;
        } else {
          break;
        }
      }
      return matched;
    };

    for (const tc of detail.tool_calls) {
      const t = findTurnForTime(tc.created_at);
      if (t) {
        byTurn.get(t.id)?.tools.push(tc);
      } else {
        preTools.push(tc);
      }
    }

    const inlineEventTypes = new Set([
      'customer_verified',
      'language_switched',
      'confirmation',
    ]);
    for (const ev of detail.events) {
      if (!inlineEventTypes.has(ev.event_type)) continue;
      const t = findTurnForTime(ev.created_at);
      if (t) {
        byTurn.get(t.id)?.events.push(ev);
      }
    }

    for (const esc of detail.escalations || []) {
      const byIndex =
        esc.turn_index != null
          ? turns.find((t) => t.turn_index === esc.turn_index) ?? null
          : null;
      const target = byIndex || findTurnForTime(esc.escalated_at);
      if (target) {
        byTurn.get(target.id)?.escalations.push(esc);
      } else {
        preEscalations.push(esc);
      }
    }

    return { preTools, preEscalations, byTurn };
  }, [detail]);

  const primaryEscalation = detail?.escalations?.[0];
  const isEscalated =
    Boolean(detail?.call.escalated) || (detail?.escalations?.length ?? 0) > 0;

  return (
    <Sheet open={Boolean(callId)} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="flex w-full flex-col gap-0 p-0 sm:max-w-2xl">
        <SheetHeader className="border-b px-6 py-5">
          <div className="flex flex-wrap items-center gap-2 pr-8">
            <SheetTitle className="text-base">
              {detail?.call.verified_customer_name || 'Call Inspector'}
            </SheetTitle>
            {detail?.call && (
              <Badge
                variant={detail.call.status === 'active' ? 'default' : 'secondary'}
                className={cn(
                  'text-[10px] uppercase',
                  detail.call.status === 'active' &&
                    'bg-emerald-100 text-emerald-800 hover:bg-emerald-100'
                )}
              >
                {detail.call.status}
              </Badge>
            )}
            {detail?.call.outcome && (
              <Badge variant="outline" className="font-mono text-[10px]">
                {detail.call.outcome}
              </Badge>
            )}
            {detail?.call.friction_score != null && (
              <Badge
                variant="secondary"
                className={cn(
                  'text-[10px] tabular-nums',
                  detail.call.friction_score >= 40 &&
                    'bg-amber-100 text-amber-800 hover:bg-amber-100'
                )}
              >
                Friction {Math.round(detail.call.friction_score)}
              </Badge>
            )}
          </div>
          <SheetDescription className="font-mono text-xs">
            {callId}
            {detail?.call.verified_cif_id ? ` • ${detail.call.verified_cif_id}` : ''}
            {detail?.call.transport ? ` • ${detail.call.transport}` : ''}
          </SheetDescription>

          {isEscalated && (
            <div className="mt-2 flex flex-wrap items-center gap-1.5 rounded-lg border border-red-200 bg-red-50 px-3 py-1.5 text-[11px] text-red-800">
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-red-600" />
              <span>
                Escalated
                {primaryEscalation?.turn_index != null
                  ? ` at Turn #${primaryEscalation.turn_index}`
                  : ''}
                {detail?.call.escalated_at
                  ? ` • ${fmtTime(detail.call.escalated_at)}`
                  : ''}
                {detail?.call.escalation_department
                  ? ` → ${detail.call.escalation_department}`
                  : ''}
              </span>
            </div>
          )}
        </SheetHeader>

        <Tabs defaultValue="overview" className="flex flex-1 flex-col overflow-hidden">
          <div className="border-b bg-muted/40 px-6 py-2.5">
            <TabsList className="h-9">
              <TabsTrigger value="overview" className="gap-1.5 text-xs">
                <MessageSquare className="h-3.5 w-3.5" />
                Overview
              </TabsTrigger>
              <TabsTrigger value="latency" className="gap-1.5 text-xs">
                <Clock className="h-3.5 w-3.5" />
                Latency ({detail?.turns.length ?? 0})
              </TabsTrigger>
              <TabsTrigger value="tools" className="gap-1.5 text-xs">
                <Wrench className="h-3.5 w-3.5" />
                Tool Calls ({detail?.tool_calls.length ?? 0})
              </TabsTrigger>
              <TabsTrigger value="events" className="gap-1.5 text-xs">
                <Activity className="h-3.5 w-3.5" />
                Audit Events ({detail?.events.length ?? 0})
              </TabsTrigger>
            </TabsList>
          </div>

          {loading && (
            <div className="flex-1 p-6">
              <p className="py-12 text-center text-sm text-muted-foreground">
                Loading call timeline...
              </p>
            </div>
          )}

          {error && (
            <div className="flex-1 p-6">
              <div className="rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-xs text-red-700">
                Failed to load call detail: {error}
              </div>
            </div>
          )}

          {!loading && !error && detail && (
            <>
              <TabsContent
                value="overview"
                className="mt-0 flex flex-1 flex-col overflow-hidden"
              >
                <MessageScrollerProvider autoScroll={false}>
                  <MessageScroller className="flex-1">
                    <MessageScrollerViewport className="p-6">
                      <MessageScrollerContent className="gap-6">
                        {turnBuckets.preTools.length > 0 && (
                          <MessageScrollerItem messageId="pre-tools">
                            <TurnChainOfThought
                              tools={turnBuckets.preTools}
                              events={[]}
                            />
                          </MessageScrollerItem>
                        )}

                        {turnBuckets.preEscalations.map((esc) => (
                          <MessageScrollerItem
                            key={`pre-esc-${esc.escalation_id}`}
                            messageId={`pre-esc-${esc.escalation_id}`}
                          >
                            <EscalationMarkerCard esc={esc} />
                          </MessageScrollerItem>
                        ))}

                        {detail.turns.length === 0 ? (
                          <p className="py-8 text-center text-sm text-muted-foreground">
                            No conversation messages recorded yet.
                          </p>
                        ) : (
                          detail.turns.map((turn) => {
                            const bucket = turnBuckets.byTurn.get(turn.id);
                            return (
                              <MessageScrollerItem
                                key={turn.id}
                                messageId={String(turn.id)}
                                scrollAnchor={Boolean(turn.user_text)}
                              >
                                <div className="flex flex-col gap-4">
                                  {turn.user_text && (
                                    <Message align="end">
                                      <MessageContent>
                                        <Bubble align="end" variant="muted">
                                          <BubbleContent className="px-4 py-2.5 text-[14px]">
                                            {turn.user_text}
                                          </BubbleContent>
                                        </Bubble>
                                      </MessageContent>
                                    </Message>
                                  )}

                                  {bucket && (
                                    <TurnChainOfThought
                                      tools={bucket.tools}
                                      events={bucket.events}
                                    />
                                  )}

                                  {turn.bot_text && (
                                    <Message align="start">
                                      <MessageContent>
                                        <Bubble align="start" variant="ghost">
                                          <BubbleContent className="text-[14px] text-foreground">
                                            {turn.bot_text}
                                          </BubbleContent>
                                        </Bubble>
                                      </MessageContent>
                                    </Message>
                                  )}

                                  {bucket?.escalations.map((esc) => (
                                    <EscalationMarkerCard
                                      key={esc.escalation_id}
                                      esc={esc}
                                    />
                                  ))}
                                </div>
                              </MessageScrollerItem>
                            );
                          })
                        )}
                      </MessageScrollerContent>
                    </MessageScrollerViewport>
                    <MessageScrollerButton />
                  </MessageScroller>
                </MessageScrollerProvider>
              </TabsContent>

              <TabsContent
                value="latency"
                className="mt-0 flex-1 overflow-y-auto p-6"
              >
                <div className="flex flex-col gap-4">
                  {detail.turns.length === 0 ? (
                    <p className="py-8 text-center text-sm text-muted-foreground">
                      No turn latency metrics recorded yet.
                    </p>
                  ) : (
                    detail.turns.map((turn) => (
                      <Card key={turn.id} className="gap-3 py-4 shadow-none">
                        <CardHeader className="px-5 py-0">
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <CardTitle className="text-xs font-semibold">
                              Turn #{turn.turn_index} • {fmtTime(turn.started_at)}
                            </CardTitle>
                            <div className="flex flex-wrap items-center gap-1.5">
                              {turn.recognized_intent && (
                                <Badge variant="outline" className="font-mono text-[10px]">
                                  {turn.recognized_intent}
                                </Badge>
                              )}
                              {turn.stt_language && (
                                <Badge
                                  variant="secondary"
                                  className="font-mono text-[10px]"
                                >
                                  STT: {turn.stt_language}
                                </Badge>
                              )}
                              {turn.tts_mode && (
                                <Badge
                                  variant="secondary"
                                  className="font-mono text-[10px]"
                                >
                                  TTS: {turn.tts_mode}
                                </Badge>
                              )}
                              {turn.interrupted === 1 && (
                                <Badge className="bg-amber-100 text-[10px] text-amber-800 hover:bg-amber-100">
                                  Interrupted
                                </Badge>
                              )}
                            </div>
                          </div>
                        </CardHeader>

                        <CardContent className="space-y-3 px-5">
                          {turn.user_text && (
                            <p className="truncate text-xs text-muted-foreground">
                              &ldquo;{turn.user_text}&rdquo;
                            </p>
                          )}

                          <Separator />

                          <div className="grid grid-cols-2 gap-3 text-xs tabular-nums sm:grid-cols-4">
                            <div>
                              <span className="block text-[11px] text-muted-foreground">
                                E2E
                              </span>
                              <strong>{fmtMs(turn.turn_e2e_ms)}</strong>
                            </div>
                            <div>
                              <span className="block text-[11px] text-muted-foreground">
                                LLM TTFB
                              </span>
                              <strong>{fmtMs(turn.llm_ttfb_ms)}</strong>
                            </div>
                            <div>
                              <span className="block text-[11px] text-muted-foreground">
                                TTS TTFB
                              </span>
                              <strong>{fmtMs(turn.tts_ttfb_ms)}</strong>
                            </div>
                            <div>
                              <span className="block text-[11px] text-muted-foreground">
                                TTS TTFA
                              </span>
                              <strong>{fmtMs(turn.tts_ttfa_ms)}</strong>
                            </div>
                          </div>

                          {turn.prompt_tokens != null && (
                            <div className="flex flex-wrap gap-3 text-[11px] tabular-nums text-muted-foreground">
                              <span>Prompt: {turn.prompt_tokens}</span>
                              <span>Completion: {turn.completion_tokens ?? 0}</span>
                              {turn.cache_read_tokens != null && (
                                <span>Cached: {turn.cache_read_tokens}</span>
                              )}
                              {turn.stt_audio_s != null && (
                                <span>Audio: {turn.stt_audio_s.toFixed(1)}s</span>
                              )}
                            </div>
                          )}
                        </CardContent>
                      </Card>
                    ))
                  )}
                </div>
              </TabsContent>

              <TabsContent
                value="tools"
                className="mt-0 flex-1 overflow-y-auto p-6"
              >
                <div className="flex flex-col gap-3">
                  {detail.tool_calls.length === 0 ? (
                    <p className="py-8 text-center text-sm text-muted-foreground">
                      No tool calls recorded in this session.
                    </p>
                  ) : (
                    detail.tool_calls.map((tc) => (
                      <Card key={tc.id} className="gap-2 py-4 shadow-none">
                        <CardHeader className="px-5 py-0">
                          <div className="flex items-center justify-between gap-2">
                            <div className="flex items-center gap-2">
                              <span className="font-mono text-xs font-semibold">
                                {tc.tool_name}
                              </span>
                              <Badge
                                variant={
                                  tc.success === 1 ? 'secondary' : 'destructive'
                                }
                                className={cn(
                                  'text-[10px]',
                                  tc.success === 1 &&
                                    'bg-emerald-50 text-emerald-700 hover:bg-emerald-50'
                                )}
                              >
                                {tc.status_code ?? (tc.success === 1 ? 'OK' : 'ERR')}
                              </Badge>
                            </div>
                            <span className="text-xs tabular-nums text-muted-foreground">
                              {fmtMs(tc.latency_ms)} • {fmtTime(tc.created_at)}
                            </span>
                          </div>
                        </CardHeader>
                        <CardContent className="space-y-2 px-5">
                          {tc.outcome && (
                            <p className="text-xs text-muted-foreground">
                              Outcome:{' '}
                              <span className="font-mono text-foreground">
                                {tc.outcome}
                              </span>
                            </p>
                          )}
                          {tc.error_msg && (
                            <p className="text-xs text-red-600">{tc.error_msg}</p>
                          )}
                          {tc.arguments && (
                            <pre className="overflow-x-auto rounded-lg bg-muted/60 p-3 font-mono text-[11px] text-foreground">
                              {JSON.stringify(tc.arguments, null, 2)}
                            </pre>
                          )}
                        </CardContent>
                      </Card>
                    ))
                  )}
                </div>
              </TabsContent>

              <TabsContent
                value="events"
                className="mt-0 flex-1 overflow-y-auto p-6"
              >
                <div className="flex flex-col gap-2.5">
                  {detail.events.length === 0 ? (
                    <p className="py-8 text-center text-sm text-muted-foreground">
                      No audit events recorded.
                    </p>
                  ) : (
                    detail.events.map((ev) => (
                      <Card key={ev.id} className="gap-1 px-5 py-3.5 shadow-none">
                        <div className="flex items-start justify-between gap-3">
                          <div className="space-y-1">
                            <div className="flex items-center gap-2">
                              <Badge
                                variant={
                                  ev.severity === 'error'
                                    ? 'destructive'
                                    : 'secondary'
                                }
                                className={cn(
                                  'text-[10px] uppercase',
                                  ev.severity === 'warning' &&
                                    'bg-amber-100 text-amber-800 hover:bg-amber-100'
                                )}
                              >
                                {ev.severity}
                              </Badge>
                              <span className="font-mono text-xs font-medium">
                                {ev.event_type}
                              </span>
                            </div>
                            {ev.message && (
                              <p className="text-xs text-muted-foreground">
                                {ev.message}
                              </p>
                            )}
                          </div>
                          <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground">
                            {fmtTime(ev.created_at)}
                          </span>
                        </div>
                      </Card>
                    ))
                  )}
                </div>
              </TabsContent>
            </>
          )}
        </Tabs>
      </SheetContent>
    </Sheet>
  );
}
