'use client';

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  BarChart3,
  Calendar,
  CheckCircle2,
  Clock,
  Flame,
  PhoneCall,
  RefreshCw,
  Search,
  ShieldCheck,
  Wrench,
  X,
} from 'lucide-react';
import { CallInspectorDrawer } from '@/components/audit/CallInspectorDrawer';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Separator } from '@/components/ui/separator';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { cn } from '@/lib/utils';
import {
  AuditAnalytics,
  AuditCall,
  AuditSummary,
  AuditToolCall,
  EscalationRecord,
  EscalationStatus,
} from '@/types/telemetry';

type CallFilter = 'all' | 'active' | 'ended' | 'escalated';
type ToolSuccessFilter = 'all' | 'true' | 'false';
type EscalationFilter = 'all' | EscalationStatus;

const DEFAULT_BASE_URL =
  process.env.NEXT_PUBLIC_AUDIT_BASE_URL || 'https://13.201.186.110.sslip.io';
const AUDIT_API_KEY = process.env.NEXT_PUBLIC_AUDIT_API_KEY || '';

const DEPARTMENTS = [
  'ALL',
  'CUSTOMER_SUPPORT',
  'CARDS_TEAM',
  'LOANS_CREDIT',
  'ACCOUNTS_KYC',
  'PAYMENTS_DISPUTES',
  'WEALTH_INSURANCE',
  'GRIEVANCE_REDRESSAL',
];

const URGENCIES = ['ALL', 'CRITICAL', 'HIGH', 'NORMAL', 'LOW'];

function fmtMs(val: number | null | undefined) {
  return val != null ? `${Math.round(val)} ms` : '—';
}

function fmtDuration(seconds: number | null | undefined) {
  if (seconds == null) return '—';
  const mins = Math.floor(seconds / 60);
  const secs = Math.round(seconds % 60);
  return `${mins}m ${String(secs).padStart(2, '0')}s`;
}

function fmtDateTime(iso: string) {
  try {
    return new Date(iso).toLocaleString([], {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  } catch {
    return iso;
  }
}

function isWithinDateRange(iso: string, fromDate: string, toDate: string) {
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return true;
  if (fromDate) {
    const start = new Date(`${fromDate}T00:00:00`).getTime();
    if (ts < start) return false;
  }
  if (toDate) {
    const end = new Date(`${toDate}T23:59:59.999`).getTime();
    if (ts > end) return false;
  }
  return true;
}

export default function AuditDashboardPage() {
  const [baseUrl, setBaseUrl] = useState(DEFAULT_BASE_URL);
  const [fromDate, setFromDate] = useState('');
  const [toDate, setToDate] = useState('');
  const [autoRefresh, setAutoRefresh] = useState(true);

  const [summary, setSummary] = useState<AuditSummary | null>(null);
  const [calls, setCalls] = useState<AuditCall[]>([]);
  const [callsTotal, setCallsTotal] = useState(0);
  const [toolCalls, setToolCalls] = useState<AuditToolCall[]>([]);
  const [escalations, setEscalations] = useState<EscalationRecord[]>([]);
  const [escCounts, setEscCounts] = useState<Record<EscalationStatus, number>>({
    UNRESOLVED: 0,
    IN_PROGRESS: 0,
    RESOLVED: 0,
  });
  const [analytics, setAnalytics] = useState<AuditAnalytics | null>(null);

  const [callFilter, setCallFilter] = useState<CallFilter>('all');
  const [cifSearch, setCifSearch] = useState('');
  const [toolFilter, setToolFilter] = useState<ToolSuccessFilter>('all');
  const [toolSearch, setToolSearch] = useState('');
  const [escFilter, setEscFilter] = useState<EscalationFilter>('all');
  const [deptFilter, setDeptFilter] = useState('ALL');
  const [urgencyFilter, setUrgencyFilter] = useState('ALL');
  const [expandedEscId, setExpandedEscId] = useState<string | null>(null);

  const [resolvingEsc, setResolvingEsc] = useState<EscalationRecord | null>(null);
  const [resolutionNotes, setResolutionNotes] = useState('');
  const [resolvedBy, setResolvedBy] = useState('ops_team');
  const [submittingEscId, setSubmittingEscId] = useState<string | null>(null);

  const [selectedCallId, setSelectedCallId] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);

  const headers = useMemo<Record<string, string>>(() => {
    const h: Record<string, string> = {};
    if (AUDIT_API_KEY) h['X-Audit-Key'] = AUDIT_API_KEY;
    return h;
  }, []);

  const computedHours = useMemo(() => {
    if (!fromDate) return null;
    const fromTs = new Date(`${fromDate}T00:00:00`).getTime();
    const diffHours = Math.ceil((Date.now() - fromTs) / 3_600_000);
    return Math.max(1, Math.min(720, diffHours));
  }, [fromDate]);

  const fetchAll = useCallback(async () => {
    setError(null);
    const cleanBase = baseUrl.replace(/\/+$/, '');
    const hoursQs = computedHours != null ? `hours=${computedHours}` : '';
    const summaryUrl = hoursQs
      ? `${cleanBase}/api/audit/summary?${hoursQs}`
      : `${cleanBase}/api/audit/summary`;

    const callsParams = new URLSearchParams({ limit: '100', offset: '0' });
    if (callFilter === 'active' || callFilter === 'ended') {
      callsParams.set('status', callFilter);
    } else if (callFilter === 'escalated') {
      callsParams.set('escalated', 'true');
    }
    if (cifSearch.trim()) callsParams.set('cif_id', cifSearch.trim());

    const toolsParams = new URLSearchParams({ limit: '100' });
    if (toolFilter !== 'all') toolsParams.set('success', toolFilter);
    if (toolSearch.trim()) toolsParams.set('tool_name', toolSearch.trim());

    const escParams = new URLSearchParams({ limit: '100', offset: '0' });
    if (escFilter !== 'all') escParams.set('status', escFilter);
    if (deptFilter !== 'ALL') escParams.set('department', deptFilter);
    if (urgencyFilter !== 'ALL') escParams.set('urgency', urgencyFilter);
    if (computedHours != null) escParams.set('hours', String(computedHours));

    const analyticsParams = new URLSearchParams({ limit: '20' });
    if (computedHours != null) analyticsParams.set('hours', String(computedHours));

    try {
      const [sumRes, callsRes, toolsRes, escRes, analyticsRes] = await Promise.all([
        fetch(summaryUrl, { headers }),
        fetch(`${cleanBase}/api/audit/calls?${callsParams.toString()}`, { headers }),
        fetch(`${cleanBase}/api/audit/tool-calls?${toolsParams.toString()}`, {
          headers,
        }),
        fetch(`${cleanBase}/api/audit/escalations?${escParams.toString()}`, {
          headers,
        }).catch(() => null),
        fetch(`${cleanBase}/api/audit/analytics?${analyticsParams.toString()}`, {
          headers,
        }).catch(() => null),
      ]);

      if (!sumRes.ok) {
        throw new Error(`Summary endpoint returned HTTP ${sumRes.status}`);
      }

      const sumJson = await sumRes.json();
      if (sumJson.success) setSummary(sumJson.data);

      if (callsRes.ok) {
        const callsJson = await callsRes.json();
        if (callsJson.success) {
          setCalls(callsJson.data.calls || []);
          setCallsTotal(callsJson.data.total ?? 0);
        }
      }

      if (toolsRes.ok) {
        const toolsJson = await toolsRes.json();
        if (toolsJson.success) {
          setToolCalls(toolsJson.data || []);
        }
      }

      if (escRes && escRes.ok) {
        const escJson = await escRes.json();
        if (escJson.success) {
          setEscalations(escJson.data.escalations || []);
          if (escJson.data.counts_by_status) {
            setEscCounts(escJson.data.counts_by_status);
          }
        }
      }

      if (analyticsRes && analyticsRes.ok) {
        const anJson = await analyticsRes.json();
        if (anJson.success) {
          setAnalytics(anJson.data);
        }
      }

      setLastUpdated(new Date());
    } catch (err) {
      setError(
        err instanceof Error ? err.message : 'Unable to reach telemetry API.'
      );
    } finally {
      setLoading(false);
    }
  }, [
    baseUrl,
    computedHours,
    callFilter,
    cifSearch,
    toolFilter,
    toolSearch,
    escFilter,
    deptFilter,
    urgencyFilter,
    headers,
  ]);

  useEffect(() => {
    void fetchAll();
  }, [fetchAll]);

  useEffect(() => {
    if (!autoRefresh) return;
    const id = window.setInterval(() => {
      void fetchAll();
    }, 5000);
    return () => window.clearInterval(id);
  }, [autoRefresh, fetchAll]);

  const handleUpdateEscalation = async (
    escalationId: string,
    status: EscalationStatus,
    notes?: string,
    actor?: string
  ) => {
    setSubmittingEscId(escalationId);
    const cleanBase = baseUrl.replace(/\/+$/, '');
    try {
      const res = await fetch(
        `${cleanBase}/api/audit/escalations/${encodeURIComponent(escalationId)}`,
        {
          method: 'PATCH',
          headers: {
            'Content-Type': 'application/json',
            ...headers,
          },
          body: JSON.stringify({
            resolution_status: status,
            ...(notes ? { resolution_notes: notes } : {}),
            ...(actor ? { resolved_by: actor } : {}),
          }),
        }
      );
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      setResolvingEsc(null);
      setResolutionNotes('');
      await fetchAll();
    } catch (err) {
      setError(
        err instanceof Error ? err.message : 'Failed to update escalation.'
      );
    } finally {
      setSubmittingEscId(null);
    }
  };

  const filteredCalls = useMemo(
    () => calls.filter((c) => isWithinDateRange(c.started_at, fromDate, toDate)),
    [calls, fromDate, toDate]
  );

  const filteredToolCalls = useMemo(
    () =>
      toolCalls.filter((tc) => isWithinDateRange(tc.created_at, fromDate, toDate)),
    [toolCalls, fromDate, toDate]
  );

  const filteredEscalations = useMemo(
    () =>
      escalations.filter((e) =>
        isWithinDateRange(e.escalated_at, fromDate, toDate)
      ),
    [escalations, fromDate, toDate]
  );

  const totalLangTurns = useMemo(() => {
    if (!summary?.languages) return 0;
    return Object.values(summary.languages).reduce((a, b) => a + b, 0);
  }, [summary]);

  const verifiedRate = useMemo(() => {
    if (!summary?.calls.total) return '0%';
    return `${Math.round((summary.calls.verified / summary.calls.total) * 100)}%`;
  }, [summary]);

  const unresolvedBadgeCount =
    escCounts.UNRESOLVED || summary?.escalations?.unresolved || 0;

  return (
    <div className="min-h-screen bg-muted/30 text-foreground">
      {/* Top Header */}
      <header className="sticky top-0 z-30 border-b bg-background/95 backdrop-blur">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-4 px-6 py-4">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-primary text-primary-foreground">
              <Activity className="h-4 w-4" />
            </div>
            <div>
              <h1 className="text-base font-semibold tracking-tight">
                AUVOICE Telemetry & Audit
              </h1>
              <p className="text-xs text-muted-foreground">
                {lastUpdated
                  ? `Updated ${lastUpdated.toLocaleTimeString()}`
                  : 'Connecting to telemetry.db...'}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <div className="flex flex-wrap items-center gap-2 rounded-lg border bg-background px-3 py-1.5">
              <Calendar className="h-3.5 w-3.5 text-muted-foreground" />
              <span className="text-xs text-muted-foreground">From</span>
              <Input
                type="date"
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
                aria-label="From date"
                className="h-7 w-[132px] border-0 bg-transparent px-1 text-xs shadow-none focus-visible:ring-0"
              />
              <Separator orientation="vertical" className="h-4" />
              <span className="text-xs text-muted-foreground">To</span>
              <Input
                type="date"
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
                aria-label="To date"
                className="h-7 w-[132px] border-0 bg-transparent px-1 text-xs shadow-none focus-visible:ring-0"
              />
              {(fromDate || toDate) && (
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-6 w-6"
                  onClick={() => {
                    setFromDate('');
                    setToDate('');
                  }}
                  aria-label="Clear date range"
                >
                  <X className="h-3 w-3" />
                </Button>
              )}
            </div>

            <Button
              variant="outline"
              size="sm"
              onClick={() => setAutoRefresh((v) => !v)}
              className={cn(
                'h-9 gap-1.5 text-xs',
                autoRefresh &&
                  'border-emerald-200 bg-emerald-50 text-emerald-700 hover:bg-emerald-100'
              )}
            >
              <span
                className={cn(
                  'h-1.5 w-1.5 rounded-full',
                  autoRefresh ? 'animate-pulse bg-emerald-500' : 'bg-zinc-400'
                )}
              />
              {autoRefresh ? 'Live 5s' : 'Paused'}
            </Button>

            <Button
              variant="outline"
              size="icon"
              className="h-9 w-9"
              onClick={() => void fetchAll()}
              aria-label="Refresh telemetry"
            >
              <RefreshCw className="h-4 w-4" />
            </Button>
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-6xl px-6 py-8">
        {error && (
          <Card className="mb-6 border-amber-200 bg-amber-50/70 py-4 shadow-none">
            <CardContent className="flex flex-wrap items-center justify-between gap-3 px-6 text-xs text-amber-950">
              <div>
                <strong>Telemetry notice:</strong> {error} (Endpoint:{' '}
                <span className="font-mono">{baseUrl}</span>)
              </div>
              <div className="flex items-center gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    setBaseUrl((prev) =>
                      prev.includes('localhost')
                        ? 'https://13.201.186.110.sslip.io'
                        : 'http://localhost:8000'
                    )
                  }
                >
                  Switch to{' '}
                  {baseUrl.includes('localhost') ? 'Production' : 'localhost:8000'}
                </Button>
                <Button size="sm" onClick={() => void fetchAll()}>
                  Retry
                </Button>
              </div>
            </CardContent>
          </Card>
        )}

        <Tabs defaultValue="overview" className="space-y-6">
          <TabsList className="h-10 flex-wrap">
            <TabsTrigger value="overview" className="gap-2 px-4 text-xs">
              <BarChart3 className="h-3.5 w-3.5" />
              Overview
            </TabsTrigger>
            <TabsTrigger value="calls" className="gap-2 px-4 text-xs">
              <PhoneCall className="h-3.5 w-3.5" />
              Calls ({fromDate || toDate ? filteredCalls.length : callsTotal || summary?.calls.total || 0})
            </TabsTrigger>
            <TabsTrigger value="escalations" className="gap-2 px-4 text-xs">
              <AlertTriangle className="h-3.5 w-3.5" />
              Escalations
              {unresolvedBadgeCount > 0 && (
                <Badge variant="destructive" className="ml-1 h-4 px-1.5 text-[10px]">
                  {unresolvedBadgeCount}
                </Badge>
              )}
            </TabsTrigger>
            <TabsTrigger value="analytics" className="gap-2 px-4 text-xs">
              <Flame className="h-3.5 w-3.5" />
              Friction & Analytics
            </TabsTrigger>
            <TabsTrigger value="tools" className="gap-2 px-4 text-xs">
              <Wrench className="h-3.5 w-3.5" />
              Tool Activity ({fromDate || toDate ? filteredToolCalls.length : summary?.tools.total_calls ?? toolCalls.length})
            </TabsTrigger>
            <TabsTrigger value="latency" className="gap-2 px-4 text-xs">
              <Clock className="h-3.5 w-3.5" />
              Latency & Languages
            </TabsTrigger>
          </TabsList>

          {/* TAB 1: OVERVIEW */}
          <TabsContent value="overview" className="space-y-6">
            <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-4">
              <Card>
                <CardHeader className="pb-2">
                  <div className="flex items-center justify-between">
                    <CardDescription>Active Callers</CardDescription>
                    <span className="h-2.5 w-2.5 rounded-full bg-emerald-500" />
                  </div>
                  <CardTitle className="text-3xl tabular-nums">
                    {summary?.calls.active ?? 0}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  {summary?.calls.ended ?? 0} completed • Avg{' '}
                  {fmtDuration(summary?.calls.avg_duration_s)}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <div className="flex items-center justify-between">
                    <CardDescription>Total Calls & Verified</CardDescription>
                    <ShieldCheck className="h-4 w-4 text-muted-foreground" />
                  </div>
                  <CardTitle className="text-3xl tabular-nums">
                    {summary?.calls.total ?? 0}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  {summary?.calls.verified ?? 0} verified ({verifiedRate}) •{' '}
                  {summary?.calls.total_turns ?? 0} turns
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <div className="flex items-center justify-between">
                    <CardDescription>Latency (p50 / p95 E2E)</CardDescription>
                    <Clock className="h-4 w-4 text-muted-foreground" />
                  </div>
                  <CardTitle className="text-2xl tabular-nums">
                    {fmtMs(summary?.latency_ms.p50_e2e_ms)}
                    <span className="text-sm font-normal text-muted-foreground">
                      {' '}
                      / {fmtMs(summary?.latency_ms.p95_e2e_ms)}
                    </span>
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  LLM {fmtMs(summary?.latency_ms.avg_llm_ttfb_ms)} • TTS{' '}
                  {fmtMs(summary?.latency_ms.avg_tts_ttfa_ms)}
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <div className="flex items-center justify-between">
                    <CardDescription>Tool Success & Escalations</CardDescription>
                    <Wrench className="h-4 w-4 text-muted-foreground" />
                  </div>
                  <CardTitle className="text-3xl tabular-nums">
                    {summary?.tools.success_rate_pct != null
                      ? `${summary.tools.success_rate_pct.toFixed(1)}%`
                      : '—'}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  {summary?.tools.total_calls ?? 0} tools •{' '}
                  {unresolvedBadgeCount} unresolved escalations
                </CardContent>
              </Card>
            </div>

            <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">Language Distribution</CardTitle>
                  <CardDescription>
                    Turn breakdown across English, Hinglish, and Hindi
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-4">
                  {totalLangTurns === 0 ? (
                    <p className="py-6 text-center text-xs text-muted-foreground">
                      {loading ? 'Loading...' : 'No language data available'}
                    </p>
                  ) : (
                    Object.entries(summary?.languages || {}).map(([lang, count]) => {
                      const pct = Math.round((count / totalLangTurns) * 100);
                      return (
                        <div key={lang} className="space-y-1.5">
                          <div className="flex justify-between text-xs">
                            <span className="font-medium uppercase">{lang}</span>
                            <span className="tabular-nums text-muted-foreground">
                              {count} turns ({pct}%)
                            </span>
                          </div>
                          <div className="h-2 overflow-hidden rounded-full bg-muted">
                            <div
                              className="h-full rounded-full bg-primary"
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                        </div>
                      );
                    })
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">Top Banking Tools</CardTitle>
                  <CardDescription>
                    Invocations, success count, and average execution time
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="text-xs">Tool</TableHead>
                        <TableHead className="text-right text-xs">Calls</TableHead>
                        <TableHead className="text-right text-xs">Success</TableHead>
                        <TableHead className="text-right text-xs">Avg Latency</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {(summary?.tools.by_tool || []).length === 0 ? (
                        <TableRow>
                          <TableCell
                            colSpan={4}
                            className="py-6 text-center text-xs text-muted-foreground"
                          >
                            {loading ? 'Loading...' : 'No tool metrics yet'}
                          </TableCell>
                        </TableRow>
                      ) : (
                        summary?.tools.by_tool.map((t) => (
                          <TableRow key={t.tool_name}>
                            <TableCell className="font-mono text-xs font-medium">
                              {t.tool_name}
                            </TableCell>
                            <TableCell className="text-right text-xs tabular-nums">
                              {t.calls}
                            </TableCell>
                            <TableCell className="text-right text-xs tabular-nums text-emerald-700">
                              {t.success_count}
                            </TableCell>
                            <TableCell className="text-right text-xs tabular-nums">
                              {fmtMs(t.avg_latency_ms)}
                            </TableCell>
                          </TableRow>
                        ))
                      )}
                    </TableBody>
                  </Table>
                </CardContent>
              </Card>
            </div>
          </TabsContent>

          {/* TAB 2: CALLS */}
          <TabsContent value="calls">
            <Card className="gap-0 py-0">
              <div className="flex flex-wrap items-center justify-between gap-3 border-b px-6 py-4">
                <div className="flex gap-1 rounded-lg bg-muted p-1">
                  {(['all', 'active', 'ended', 'escalated'] as const).map((f) => (
                    <Button
                      key={f}
                      variant={callFilter === f ? 'secondary' : 'ghost'}
                      size="sm"
                      onClick={() => setCallFilter(f)}
                      className={cn(
                        'h-7 px-3 text-xs capitalize',
                        callFilter === f && 'bg-background shadow-xs'
                      )}
                    >
                      {f}
                    </Button>
                  ))}
                </div>

                <div className="relative w-full sm:w-64">
                  <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={cifSearch}
                    onChange={(e) => setCifSearch(e.target.value)}
                    placeholder="Filter by CIF ID (e.g. CIF100001)"
                    className="h-8 pl-8 text-xs"
                  />
                </div>
              </div>

              <div className="px-2 py-2">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="px-4 text-xs">Status</TableHead>
                      <TableHead className="text-xs">Caller</TableHead>
                      <TableHead className="text-xs">Transport</TableHead>
                      <TableHead className="text-right text-xs">Turns</TableHead>
                      <TableHead className="text-right text-xs">Tools</TableHead>
                      <TableHead className="text-right text-xs">Friction</TableHead>
                      <TableHead className="text-right text-xs">Duration</TableHead>
                      <TableHead className="px-4 text-right text-xs">Started</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredCalls.length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={8}
                          className="py-12 text-center text-xs text-muted-foreground"
                        >
                          {loading ? 'Loading calls...' : 'No calls match this filter.'}
                        </TableCell>
                      </TableRow>
                    ) : (
                      filteredCalls.map((c) => (
                        <TableRow
                          key={c.call_id}
                          onClick={() => setSelectedCallId(c.call_id)}
                          className="cursor-pointer"
                        >
                          <TableCell className="px-4 py-3">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <Badge
                                variant={c.status === 'active' ? 'default' : 'secondary'}
                                className={cn(
                                  'gap-1.5 text-[11px] capitalize',
                                  c.status === 'active' &&
                                    'bg-emerald-50 text-emerald-700 hover:bg-emerald-50'
                                )}
                              >
                                {c.status === 'active' && (
                                  <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500" />
                                )}
                                {c.status}
                              </Badge>
                              {Boolean(c.escalated) && (
                                <Badge variant="destructive" className="text-[10px]">
                                  Escalated
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="py-3">
                            <div className="text-xs font-medium">
                              {c.verified_customer_name || 'Unverified'}
                            </div>
                            <div className="font-mono text-[11px] text-muted-foreground">
                              {c.verified_cif_id || c.call_id}
                            </div>
                          </TableCell>
                          <TableCell className="py-3">
                            <Badge variant="outline" className="font-mono text-[11px]">
                              {c.transport}
                            </Badge>
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {c.turn_count}
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {c.tool_call_count}
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {c.friction_score != null ? (
                              <Badge
                                variant="secondary"
                                className={cn(
                                  'text-[10px] tabular-nums',
                                  c.friction_score >= 40 &&
                                    'bg-amber-100 text-amber-800 hover:bg-amber-100'
                                )}
                              >
                                {Math.round(c.friction_score)}
                              </Badge>
                            ) : (
                              '—'
                            )}
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {fmtDuration(c.duration_s)}
                          </TableCell>
                          <TableCell className="px-4 py-3 text-right text-xs tabular-nums text-muted-foreground">
                            {fmtDateTime(c.started_at)}
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </Card>
          </TabsContent>

          {/* TAB 3: ESCALATIONS (Unresolved Queries Queue) */}
          <TabsContent value="escalations" className="space-y-4">
            {resolvingEsc && (
              <Card className="border-zinc-300 bg-background py-4">
                <CardHeader className="px-6 py-0">
                  <CardTitle className="text-sm">
                    Resolve Escalation ({resolvingEsc.escalation_id})
                  </CardTitle>
                  <CardDescription className="text-xs">
                    {resolvingEsc.unresolved_query}
                  </CardDescription>
                </CardHeader>
                <CardContent className="mt-3 flex flex-wrap items-end gap-3 px-6">
                  <div className="min-w-[240px] flex-1 space-y-1">
                    <label className="text-[11px] font-medium text-muted-foreground">
                      Resolution Notes
                    </label>
                    <Input
                      value={resolutionNotes}
                      onChange={(e) => setResolutionNotes(e.target.value)}
                      placeholder="e.g. Called customer back with Zenith+ details"
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="w-40 space-y-1">
                    <label className="text-[11px] font-medium text-muted-foreground">
                      Resolved By
                    </label>
                    <Input
                      value={resolvedBy}
                      onChange={(e) => setResolvedBy(e.target.value)}
                      placeholder="ops_riya"
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="flex gap-2">
                    <Button
                      size="sm"
                      disabled={submittingEscId === resolvingEsc.escalation_id}
                      onClick={() =>
                        void handleUpdateEscalation(
                          resolvingEsc.escalation_id,
                          'RESOLVED',
                          resolutionNotes,
                          resolvedBy
                        )
                      }
                    >
                      Confirm Resolved
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => setResolvingEsc(null)}
                    >
                      Cancel
                    </Button>
                  </div>
                </CardContent>
              </Card>
            )}

            <Card className="gap-0 py-0">
              <div className="flex flex-wrap items-center justify-between gap-3 border-b px-6 py-4">
                <div className="flex flex-wrap gap-1 rounded-lg bg-muted p-1">
                  {(
                    [
                      { id: 'all', label: 'All' },
                      {
                        id: 'UNRESOLVED',
                        label: `Unresolved (${escCounts.UNRESOLVED})`,
                      },
                      {
                        id: 'IN_PROGRESS',
                        label: `In Progress (${escCounts.IN_PROGRESS})`,
                      },
                      { id: 'RESOLVED', label: `Resolved (${escCounts.RESOLVED})` },
                    ] as const
                  ).map((f) => (
                    <Button
                      key={f.id}
                      variant={escFilter === f.id ? 'secondary' : 'ghost'}
                      size="sm"
                      onClick={() => setEscFilter(f.id)}
                      className={cn(
                        'h-7 px-3 text-xs',
                        escFilter === f.id && 'bg-background shadow-xs'
                      )}
                    >
                      {f.label}
                    </Button>
                  ))}
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <select
                    value={deptFilter}
                    onChange={(e) => setDeptFilter(e.target.value)}
                    aria-label="Filter by department"
                    className="h-8 rounded-md border bg-background px-2.5 text-xs text-foreground"
                  >
                    {DEPARTMENTS.map((d) => (
                      <option key={d} value={d}>
                        {d === 'ALL' ? 'All Departments' : d}
                      </option>
                    ))}
                  </select>

                  <select
                    value={urgencyFilter}
                    onChange={(e) => setUrgencyFilter(e.target.value)}
                    aria-label="Filter by urgency"
                    className="h-8 rounded-md border bg-background px-2.5 text-xs text-foreground"
                  >
                    {URGENCIES.map((u) => (
                      <option key={u} value={u}>
                        {u === 'ALL' ? 'All Urgencies' : u}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div className="px-2 py-2">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="px-4 text-xs">Status & Urgency</TableHead>
                      <TableHead className="text-xs">Unresolved Query</TableHead>
                      <TableHead className="text-xs">Department & Reason</TableHead>
                      <TableHead className="text-xs">When & Where</TableHead>
                      <TableHead className="text-xs">Caller</TableHead>
                      <TableHead className="px-4 text-right text-xs">Actions</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredEscalations.length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={6}
                          className="py-12 text-center text-xs text-muted-foreground"
                        >
                          {loading
                            ? 'Loading escalations...'
                            : 'No escalated queries found.'}
                        </TableCell>
                      </TableRow>
                    ) : (
                      filteredEscalations.map((esc) => {
                        const isExpanded = expandedEscId === esc.escalation_id;
                        return (
                          <TableRow key={esc.escalation_id}>
                            <TableCell className="px-4 py-3 align-top">
                              <div className="flex flex-col items-start gap-1">
                                <Badge
                                  variant={
                                    esc.resolution_status === 'UNRESOLVED'
                                      ? 'destructive'
                                      : 'secondary'
                                  }
                                  className={cn(
                                    'text-[10px]',
                                    esc.resolution_status === 'IN_PROGRESS' &&
                                      'bg-amber-100 text-amber-800 hover:bg-amber-100',
                                    esc.resolution_status === 'RESOLVED' &&
                                      'bg-emerald-50 text-emerald-700 hover:bg-emerald-50'
                                  )}
                                >
                                  {esc.resolution_status}
                                </Badge>
                                <Badge
                                  variant="outline"
                                  className={cn(
                                    'text-[10px]',
                                    (esc.urgency === 'CRITICAL' ||
                                      esc.urgency === 'HIGH') &&
                                      'border-red-200 text-red-700'
                                  )}
                                >
                                  {esc.urgency}
                                </Badge>
                              </div>
                            </TableCell>

                            <TableCell className="max-w-sm py-3 align-top">
                              <div className="text-xs font-medium text-foreground">
                                {esc.unresolved_query}
                              </div>
                              <div className="mt-1 flex flex-wrap items-center gap-1.5">
                                {esc.recognized_intent && (
                                  <Badge
                                    variant="secondary"
                                    className="font-mono text-[10px]"
                                  >
                                    {esc.recognized_intent}
                                  </Badge>
                                )}
                                <button
                                  type="button"
                                  onClick={() =>
                                    setExpandedEscId(
                                      isExpanded ? null : esc.escalation_id
                                    )
                                  }
                                  className="text-[11px] font-medium text-muted-foreground underline hover:text-foreground"
                                >
                                  {isExpanded ? 'Hide summary' : 'Context summary'}
                                </button>
                              </div>
                              {isExpanded && esc.context_summary && (
                                <p className="mt-2 rounded-lg bg-muted/60 p-2.5 text-[11px] leading-relaxed text-muted-foreground">
                                  {esc.context_summary}
                                </p>
                              )}
                            </TableCell>

                            <TableCell className="py-3 align-top">
                              <div className="font-mono text-xs font-medium">
                                {esc.department}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                {esc.reason_category}
                              </div>
                            </TableCell>

                            <TableCell className="py-3 align-top">
                              <div className="text-xs tabular-nums">
                                {fmtDateTime(esc.escalated_at)}
                              </div>
                              <div className="mt-1 flex items-center gap-1.5">
                                {esc.turn_index != null && (
                                  <Badge variant="outline" className="text-[10px]">
                                    Turn #{esc.turn_index}
                                  </Badge>
                                )}
                                <button
                                  type="button"
                                  onClick={() => setSelectedCallId(esc.call_id)}
                                  className="font-mono text-[11px] text-primary underline"
                                >
                                  {esc.call_id}
                                </button>
                              </div>
                            </TableCell>

                            <TableCell className="py-3 align-top">
                              <div className="text-xs font-medium">
                                {esc.verified_customer_name || 'Unverified'}
                              </div>
                              <div className="font-mono text-[11px] text-muted-foreground">
                                {esc.verified_cif_id || '—'}
                              </div>
                            </TableCell>

                            <TableCell className="px-4 py-3 text-right align-top">
                              <div className="flex justify-end gap-1.5">
                                {esc.resolution_status === 'UNRESOLVED' && (
                                  <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={submittingEscId === esc.escalation_id}
                                    onClick={() =>
                                      void handleUpdateEscalation(
                                        esc.escalation_id,
                                        'IN_PROGRESS'
                                      )
                                    }
                                    className="h-7 px-2.5 text-[11px]"
                                  >
                                    Start Review
                                  </Button>
                                )}
                                {esc.resolution_status !== 'RESOLVED' ? (
                                  <Button
                                    size="sm"
                                    disabled={submittingEscId === esc.escalation_id}
                                    onClick={() => {
                                      setResolvingEsc(esc);
                                      setResolutionNotes(esc.resolution_notes || '');
                                    }}
                                    className="h-7 px-2.5 text-[11px]"
                                  >
                                    Mark Resolved
                                  </Button>
                                ) : (
                                  <span className="inline-flex items-center gap-1 text-[11px] text-emerald-700">
                                    <CheckCircle2 className="h-3.5 w-3.5" />
                                    {esc.resolved_by || 'Resolved'}
                                  </span>
                                )}
                              </div>
                            </TableCell>
                          </TableRow>
                        );
                      })
                    )}
                  </TableBody>
                </Table>
              </div>
            </Card>
          </TabsContent>

          {/* TAB 4: FRICTION & ANALYTICS */}
          <TabsContent value="analytics" className="space-y-6">
            <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-4">
              <Card>
                <CardHeader className="pb-2">
                  <CardDescription>Escalation Rate</CardDescription>
                  <CardTitle className="text-3xl tabular-nums">
                    {analytics?.overview.escalation_rate_pct != null
                      ? `${analytics.overview.escalation_rate_pct.toFixed(1)}%`
                      : '—'}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  {analytics?.overview.escalated_calls ?? 0} escalated of{' '}
                  {analytics?.overview.total_calls ?? 0} calls
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardDescription>Unresolved Queries</CardDescription>
                  <CardTitle className="text-3xl tabular-nums">
                    {analytics?.overview.unresolved_count ?? 0}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  {analytics?.overview.in_progress_count ?? 0} in progress •{' '}
                  {analytics?.overview.resolved_escalation_count ?? 0} resolved
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardDescription>Avg Friction Score</CardDescription>
                  <CardTitle className="text-3xl tabular-nums">
                    {analytics?.overview.avg_friction_score != null
                      ? analytics.overview.avg_friction_score.toFixed(1)
                      : '—'}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  Higher score = escalations, errors, slow turns
                </CardContent>
              </Card>

              <Card>
                <CardHeader className="pb-2">
                  <CardDescription>Agent-Resolved Calls</CardDescription>
                  <CardTitle className="text-3xl tabular-nums">
                    {analytics?.overview.resolved_by_agent_calls ?? 0}
                  </CardTitle>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  Completed without human escalation
                </CardContent>
              </Card>
            </div>

            <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">
                    Unresolved Needs by Department
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-3">
                  {(analytics?.unresolved_needs.by_department || []).length === 0 ? (
                    <p className="py-6 text-center text-xs text-muted-foreground">
                      No department breakdown yet
                    </p>
                  ) : (
                    analytics?.unresolved_needs.by_department.map((d) => (
                      <div
                        key={d.department}
                        className="flex items-center justify-between rounded-lg border px-3.5 py-2.5 text-xs"
                      >
                        <span className="font-mono font-medium">
                          {d.department}
                        </span>
                        <div className="flex items-center gap-2 tabular-nums">
                          <Badge variant="destructive" className="text-[10px]">
                            {d.unresolved} unresolved
                          </Badge>
                          <span className="text-muted-foreground">
                            {d.total} total
                          </span>
                        </div>
                      </div>
                    ))
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle className="text-sm">
                    Unresolved Needs by Reason
                  </CardTitle>
                </CardHeader>
                <CardContent className="space-y-3">
                  {(analytics?.unresolved_needs.by_reason || []).length === 0 ? (
                    <p className="py-6 text-center text-xs text-muted-foreground">
                      No reason breakdown yet
                    </p>
                  ) : (
                    analytics?.unresolved_needs.by_reason.map((r) => (
                      <div
                        key={r.reason_category}
                        className="flex items-center justify-between rounded-lg border px-3.5 py-2.5 text-xs"
                      >
                        <span className="font-mono font-medium">
                          {r.reason_category}
                        </span>
                        <div className="flex items-center gap-2 tabular-nums">
                          <Badge variant="secondary" className="text-[10px]">
                            {r.unresolved} unresolved
                          </Badge>
                          <span className="text-muted-foreground">
                            {r.total} total
                          </span>
                        </div>
                      </div>
                    ))
                  )}
                </CardContent>
              </Card>
            </div>

            {/* High-Friction Journeys */}
            <Card className="gap-0 py-0">
              <CardHeader className="border-b px-6 py-4">
                <CardTitle className="text-sm">High-Friction Journeys</CardTitle>
                <CardDescription>
                  Calls ranked by server-computed friction score
                </CardDescription>
              </CardHeader>
              <div className="px-2 py-2">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="px-4 text-xs">Score</TableHead>
                      <TableHead className="text-xs">Caller / Call</TableHead>
                      <TableHead className="text-xs">Friction Reasons</TableHead>
                      <TableHead className="text-xs">Unresolved Query</TableHead>
                      <TableHead className="px-4 text-right text-xs">Outcome</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(analytics?.high_friction_journeys || []).length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={5}
                          className="py-10 text-center text-xs text-muted-foreground"
                        >
                          No high-friction journeys recorded yet.
                        </TableCell>
                      </TableRow>
                    ) : (
                      analytics?.high_friction_journeys.map((j) => (
                        <TableRow
                          key={j.call_id}
                          onClick={() => setSelectedCallId(j.call_id)}
                          className="cursor-pointer"
                        >
                          <TableCell className="px-4 py-3">
                            <Badge
                              variant={
                                j.friction_score >= 40 ? 'destructive' : 'secondary'
                              }
                              className="tabular-nums text-[11px]"
                            >
                              {j.friction_score}
                            </Badge>
                          </TableCell>
                          <TableCell className="py-3">
                            <div className="text-xs font-medium">
                              {j.verified_customer_name || 'Unverified'}
                            </div>
                            <div className="font-mono text-[11px] text-muted-foreground">
                              {j.call_id}
                            </div>
                          </TableCell>
                          <TableCell className="py-3">
                            <div className="flex flex-wrap gap-1">
                              {j.friction_reasons.map((reason) => (
                                <Badge
                                  key={reason}
                                  variant="outline"
                                  className="text-[10px]"
                                >
                                  {reason}
                                </Badge>
                              ))}
                            </div>
                          </TableCell>
                          <TableCell className="max-w-xs py-3 text-xs text-muted-foreground">
                            {j.unresolved_query || '—'}
                          </TableCell>
                          <TableCell className="px-4 py-3 text-right">
                            <Badge variant="secondary" className="font-mono text-[10px]">
                              {j.outcome}
                            </Badge>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </Card>

            {/* Tool Friction Hotspots */}
            <Card className="gap-0 py-0">
              <CardHeader className="border-b px-6 py-4">
                <CardTitle className="text-sm">Tool Friction Hotspots</CardTitle>
                <CardDescription>
                  Tools with highest failure rates and sample errors
                </CardDescription>
              </CardHeader>
              <div className="px-2 py-2">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="px-4 text-xs">Tool Name</TableHead>
                      <TableHead className="text-right text-xs">Calls</TableHead>
                      <TableHead className="text-right text-xs">Failed</TableHead>
                      <TableHead className="text-right text-xs">Failure Rate</TableHead>
                      <TableHead className="text-right text-xs">Avg Latency</TableHead>
                      <TableHead className="px-4 text-xs">Sample Error</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(analytics?.tool_friction || []).length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={6}
                          className="py-10 text-center text-xs text-muted-foreground"
                        >
                          No tool friction hotspots recorded.
                        </TableCell>
                      </TableRow>
                    ) : (
                      analytics?.tool_friction.map((tf) => (
                        <TableRow key={tf.tool_name}>
                          <TableCell className="px-4 py-3 font-mono text-xs font-medium">
                            {tf.tool_name}
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {tf.calls}
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums text-red-600">
                            {tf.failed_calls}
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {tf.failure_rate_pct.toFixed(1)}%
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {fmtMs(tf.avg_latency_ms)}
                          </TableCell>
                          <TableCell className="px-4 py-3 font-mono text-[11px] text-muted-foreground">
                            {tf.sample_error || '—'}
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </Card>
          </TabsContent>

          {/* TAB 5: TOOL ACTIVITY */}
          <TabsContent value="tools">
            <Card className="gap-0 py-0">
              <div className="flex flex-wrap items-center justify-between gap-3 border-b px-6 py-4">
                <div className="flex gap-1 rounded-lg bg-muted p-1">
                  {[
                    { id: 'all' as const, label: 'All' },
                    { id: 'true' as const, label: 'Success' },
                    { id: 'false' as const, label: 'Failed' },
                  ].map((f) => (
                    <Button
                      key={f.id}
                      variant={toolFilter === f.id ? 'secondary' : 'ghost'}
                      size="sm"
                      onClick={() => setToolFilter(f.id)}
                      className={cn(
                        'h-7 px-3 text-xs',
                        toolFilter === f.id && 'bg-background shadow-xs'
                      )}
                    >
                      {f.label}
                    </Button>
                  ))}
                </div>

                <div className="relative w-full sm:w-64">
                  <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={toolSearch}
                    onChange={(e) => setToolSearch(e.target.value)}
                    placeholder="Exact tool name (e.g. get_fd_rates)"
                    className="h-8 pl-8 text-xs"
                  />
                </div>
              </div>

              <div className="px-2 py-2">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="px-4 text-xs">Tool</TableHead>
                      <TableHead className="text-xs">Customer</TableHead>
                      <TableHead className="text-xs">Status</TableHead>
                      <TableHead className="text-xs">Outcome</TableHead>
                      <TableHead className="text-right text-xs">Latency</TableHead>
                      <TableHead className="px-4 text-right text-xs">Time</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {filteredToolCalls.length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={6}
                          className="py-12 text-center text-xs text-muted-foreground"
                        >
                          {loading ? 'Loading tool feed...' : 'No tool calls found.'}
                        </TableCell>
                      </TableRow>
                    ) : (
                      filteredToolCalls.map((tc) => (
                        <TableRow
                          key={tc.id}
                          onClick={() => setSelectedCallId(tc.call_id)}
                          className="cursor-pointer"
                        >
                          <TableCell className="px-4 py-3 font-mono text-xs font-medium">
                            {tc.tool_name}
                          </TableCell>
                          <TableCell className="py-3">
                            <div className="text-xs">
                              {tc.verified_customer_name || 'Unverified'}
                            </div>
                            <div className="font-mono text-[11px] text-muted-foreground">
                              {tc.verified_cif_id || tc.call_id}
                            </div>
                          </TableCell>
                          <TableCell className="py-3">
                            <Badge
                              variant={tc.success === 1 ? 'secondary' : 'destructive'}
                              className={cn(
                                'text-[11px]',
                                tc.success === 1 &&
                                  'bg-emerald-50 text-emerald-700 hover:bg-emerald-50'
                              )}
                            >
                              {tc.status_code ?? (tc.success === 1 ? 'OK' : 'Failed')}
                            </Badge>
                          </TableCell>
                          <TableCell className="py-3 font-mono text-[11px] text-muted-foreground">
                            {tc.outcome || tc.error_msg || '—'}
                          </TableCell>
                          <TableCell className="py-3 text-right text-xs tabular-nums">
                            {fmtMs(tc.latency_ms)}
                          </TableCell>
                          <TableCell className="px-4 py-3 text-right text-xs tabular-nums text-muted-foreground">
                            {fmtDateTime(tc.created_at)}
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            </Card>
          </TabsContent>

          {/* TAB 6: LATENCY & LANGUAGES */}
          <TabsContent value="latency" className="space-y-6">
            <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-3">
              {[
                { label: 'Average E2E Turn Latency', val: summary?.latency_ms.avg_e2e_ms },
                { label: 'p50 E2E Turn Latency', val: summary?.latency_ms.p50_e2e_ms },
                { label: 'p95 E2E Turn Latency', val: summary?.latency_ms.p95_e2e_ms },
                { label: 'Average LLM TTFB', val: summary?.latency_ms.avg_llm_ttfb_ms },
                { label: 'Average TTS TTFB', val: summary?.latency_ms.avg_tts_ttfb_ms },
                { label: 'Average TTS TTFA', val: summary?.latency_ms.avg_tts_ttfa_ms },
              ].map((m) => (
                <Card key={m.label}>
                  <CardHeader className="pb-2">
                    <CardDescription>{m.label}</CardDescription>
                    <CardTitle className="text-2xl tabular-nums">
                      {fmtMs(m.val)}
                    </CardTitle>
                  </CardHeader>
                </Card>
              ))}
            </div>

            <Card>
              <CardHeader>
                <CardTitle className="text-sm">Pipeline Stage Timing</CardTitle>
                <CardDescription>
                  Average breakdown across LLM and TTS stages
                </CardDescription>
              </CardHeader>
              <CardContent className="space-y-4">
                {[
                  {
                    name: 'LLM Time to First Byte',
                    ms: summary?.latency_ms.avg_llm_ttfb_ms,
                    color: 'bg-blue-600',
                  },
                  {
                    name: 'TTS Time to First Byte',
                    ms: summary?.latency_ms.avg_tts_ttfb_ms,
                    color: 'bg-emerald-600',
                  },
                  {
                    name: 'TTS Time to First Audio',
                    ms: summary?.latency_ms.avg_tts_ttfa_ms,
                    color: 'bg-primary',
                  },
                ].map((stage) => {
                  const pct =
                    stage.ms != null
                      ? Math.min(100, Math.round((stage.ms / 500) * 100))
                      : 0;
                  return (
                    <div key={stage.name} className="space-y-1.5">
                      <div className="flex justify-between text-xs">
                        <span className="font-medium">{stage.name}</span>
                        <span className="tabular-nums text-muted-foreground">
                          {fmtMs(stage.ms)}
                        </span>
                      </div>
                      <div className="h-2.5 overflow-hidden rounded-full bg-muted">
                        <div
                          className={cn('h-full rounded-full', stage.color)}
                          style={{ width: `${pct}%` }}
                        />
                      </div>
                    </div>
                  );
                })}
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>
      </main>

      <CallInspectorDrawer
        callId={selectedCallId}
        baseUrl={baseUrl.replace(/\/+$/, '')}
        headers={headers}
        onClose={() => setSelectedCallId(null)}
      />
    </div>
  );
}
