'use client';

import { useEffect, useRef, useState } from 'react';
import dynamic from 'next/dynamic';
import { MessageSquare, Mic, MicOff, Phone, RotateCcw, Sparkles, X } from 'lucide-react';
import { PipecatClient } from '@pipecat-ai/client-js';
import { SmallWebRTCTransport } from '@pipecat-ai/small-webrtc-transport';
import { WebSocketTransport } from '@pipecat-ai/websocket-transport';
import { AgentState } from 'sarvam-conv-ai-sdk/browser';
import { Bubble, BubbleContent } from '@/components/ui/bubble';
import { LiveWaveform } from '@/components/ui/live-waveform';
import { Message, MessageContent } from '@/components/ui/message';
import {
  MessageScroller,
  MessageScrollerButton,
  MessageScrollerContent,
  MessageScrollerItem,
  MessageScrollerProvider,
  MessageScrollerViewport,
} from '@/components/ui/message-scroller';
import { Response } from '@/components/ui/response';
import { cn } from '@/lib/utils';

const Orb = dynamic(
  () => import('@/components/ui/orb').then((m) => m.Orb),
  { ssr: false }
);

interface TranscriptItem {
  id: number;
  role: 'user' | 'bot';
  content: string;
}

const OFFER_URL =
  process.env.NEXT_PUBLIC_VOICE_OFFER_URL ||
  'https://13.201.186.110.sslip.io/offer';
const WS_URL =
  process.env.NEXT_PUBLIC_VOICE_WS_URL ||
  'wss://13.201.186.110.sslip.io/voice';
const HEALTH_URL =
  process.env.NEXT_PUBLIC_VOICE_HEALTH_URL ||
  'https://13.201.186.110.sslip.io/health';

function formatDuration(seconds: number) {
  const mins = Math.floor(seconds / 60);
  const secs = seconds % 60;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

function logLatency(event: string, ms: number, note?: string) {
  const rounded = Math.round(ms);
  console.log(`[Voice Latency] ${event}: ${rounded} ms${note ? ` (${note})` : ''}`);
  void fetch('/api/latency-log', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ event, ms: rounded, note }),
  }).catch(() => {});
}

export default function VoicePage() {
  const clientRef = useRef<PipecatClient | null>(null);
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const nextIdRef = useRef(1);
  const connectStartRef = useRef<number | null>(null);
  const connectedAtRef = useRef<number | null>(null);
  const lastUserTurnRef = useRef<number | null>(null);
  const activeBotMsgIdRef = useRef<number | null>(null);
  const hasRawLlmRef = useRef(false);
  const fallbackSourceRef = useRef<'output' | 'transcript' | null>(null);

  const [transportMode, setTransportMode] = useState<'webrtc' | 'wss'>('webrtc');
  const [agentState, setAgentState] = useState<AgentState>(AgentState.IDLE);
  const [isMuted, setIsMuted] = useState(false);
  const [audioLevel, setAudioLevel] = useState(0);
  const [elapsedSeconds, setElapsedSeconds] = useState(0);
  const [transcript, setTranscript] = useState<TranscriptItem[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [chatOpen, setChatOpen] = useState(false);
  const [mobileView, setMobileView] = useState<'orb' | 'chat'>('orb');

  const isActive =
    agentState !== AgentState.IDLE && agentState !== AgentState.ERROR;
  const isSpeaking = agentState === AgentState.SPEAKING;
  const isListening =
    (agentState === AgentState.LISTENING || agentState === AgentState.CONNECTED) &&
    !isMuted;

  useEffect(() => {
    void fetch(HEALTH_URL).catch(() => {});
  }, []);

  useEffect(() => {
    if (!isActive) {
      setElapsedSeconds(0);
      return;
    }
    const timer = window.setInterval(() => {
      setElapsedSeconds((prev) => prev + 1);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [isActive]);

  useEffect(() => {
    return () => {
      if (clientRef.current) {
        void clientRef.current.disconnect();
        clientRef.current = null;
      }
    };
  }, []);

  const handleStart = async () => {
    setError(null);
    setAgentState(AgentState.CONNECTING);
    connectStartRef.current = performance.now();
    connectedAtRef.current = null;
    lastUserTurnRef.current = null;
    activeBotMsgIdRef.current = null;
    hasRawLlmRef.current = false;
    fallbackSourceRef.current = null;

    const appendBotChunk = (
      chunk: string | undefined,
      source: 'raw' | 'output' | 'transcript'
    ) => {
      if (!chunk) return;
      if (source === 'raw') {
        if (!hasRawLlmRef.current) {
          hasRawLlmRef.current = true;
          activeBotMsgIdRef.current = null;
        }
      } else {
        if (hasRawLlmRef.current) return;
        if (fallbackSourceRef.current && fallbackSourceRef.current !== source) {
          return;
        }
        fallbackSourceRef.current = source;
      }

      const existingId = activeBotMsgIdRef.current;
      if (existingId !== null) {
        setTranscript((prev) =>
          prev.map((item) =>
            item.id === existingId
              ? { ...item, content: item.content + chunk }
              : item
          )
        );
      } else {
        const newId = nextIdRef.current++;
        activeBotMsgIdRef.current = newId;
        setTranscript((prev) => [
          ...prev,
          { id: newId, role: 'bot', content: chunk },
        ]);
      }
    };

    try {
      const healthRes = await fetch(HEALTH_URL);
      if (!healthRes.ok) {
        throw new Error(`Health check failed (${healthRes.status})`);
      }

      const transport =
        transportMode === 'webrtc'
          ? new SmallWebRTCTransport({
              webrtcUrl: OFFER_URL,
            })
          : new WebSocketTransport({
              wsUrl: WS_URL,
              recorderSampleRate: 16000,
              playerSampleRate: 24000,
            });

      const client = new PipecatClient({
        transport,
        enableMic: true,
        enableCam: false,
        callbacks: {
          onConnected: () => {
            const now = performance.now();
            connectedAtRef.current = now;
            if (connectStartRef.current !== null) {
              const ms = Math.round(now - connectStartRef.current);
              logLatency('connected', ms, transportMode);
            }
            setAgentState(AgentState.LISTENING);
          },
          onDisconnected: () => {
            setAgentState(AgentState.IDLE);
            setAudioLevel(0);
            setIsMuted(false);
          },
          onBotStartedSpeaking: () => {
            const now = performance.now();
            if (lastUserTurnRef.current !== null) {
              const ms = Math.round(now - lastUserTurnRef.current);
              logLatency('response_time', ms, `${transportMode} user -> bot audio`);
              lastUserTurnRef.current = null;
            } else if (connectedAtRef.current !== null) {
              const ms = Math.round(now - connectedAtRef.current);
              logLatency('greeting_latency', ms, transportMode);
              connectedAtRef.current = null;
            }
            setAgentState(AgentState.SPEAKING);
            setAudioLevel(75);
          },
          onBotStoppedSpeaking: () => {
            setAudioLevel(0);
            setAgentState(AgentState.LISTENING);
            activeBotMsgIdRef.current = null;
          },
          onTrackStarted: (track, participant) => {
            if (!participant?.local && track.kind === 'audio' && audioRef.current) {
              audioRef.current.srcObject = new MediaStream([track]);
              void audioRef.current.play().catch(() => {});
            }
          },
          onUserTranscript: (data) => {
            if (!data.final || !data.text?.trim()) return;
            lastUserTurnRef.current = performance.now();
            activeBotMsgIdRef.current = null;
            setTranscript((prev) => [
              ...prev,
              {
                id: nextIdRef.current++,
                role: 'user',
                content: data.text.trim(),
              },
            ]);
          },
          onBotLlmStarted: () => {
            activeBotMsgIdRef.current = null;
          },
          onLlmRawText: (data) => {
            appendBotChunk(data.text, 'raw');
          },
          onBotLlmStopped: () => {
            activeBotMsgIdRef.current = null;
          },
          onBotOutput: (data) => {
            if (!data.spoken) {
              appendBotChunk(data.text, 'output');
            }
          },
          onBotTranscript: (data) => {
            appendBotChunk(data.text, 'transcript');
          },
          onError: (msg) => {
            setError(
              typeof msg === 'string'
                ? msg
                : (msg as { data?: { message?: string } })?.data?.message ||
                    'Pipecat connection error.'
            );
            setAgentState(AgentState.ERROR);
          },
        },
      });

      clientRef.current = client;
      await client.connect();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to connect.');
      setAgentState(AgentState.ERROR);
      if (clientRef.current) {
        await clientRef.current.disconnect().catch(() => {});
        clientRef.current = null;
      }
    }
  };

  const handleStop = async () => {
    if (clientRef.current) {
      await clientRef.current.disconnect().catch(() => {});
      clientRef.current = null;
    }
    setAgentState(AgentState.IDLE);
    setAudioLevel(0);
    setIsMuted(false);
  };

  const handleToggleMute = () => {
    const client = clientRef.current;
    if (!client) return;
    const nextMuted = !isMuted;
    client.enableMic(!nextMuted);
    setIsMuted(nextMuted);
  };

  const orbColors: [string, string] = isSpeaking
    ? ['#B8D5E4', '#7EB5D6']
    : isListening
      ? ['#AACABC', '#78B098']
      : ['#C4B5FD', '#93C5FD'];

  const orbState = isSpeaking
    ? 'talking'
    : isListening
      ? 'listening'
      : agentState === AgentState.CONNECTING
        ? 'thinking'
        : null;

  return (
    <div className="flex h-[100dvh] w-full overflow-hidden rounded-none bg-zinc-100 text-zinc-900 md:bg-white">
      <audio ref={audioRef} autoPlay playsInline className="hidden" />

      {/* Main Stage (Desktop: full left pane; Mobile: smaller sharp-cornered rectangle over grayish background) */}
      <section
        className="relative m-4 flex flex-1 flex-col justify-between overflow-hidden rounded-none border border-zinc-200 shadow-sm md:m-0 md:border-0 md:shadow-none"
        style={{
          backgroundColor: '#fafafa',
          backgroundImage: 'radial-gradient(#e4e4e7 1px, transparent 1px)',
          backgroundSize: '18px 18px',
        }}
      >
        {/* Top Controls Bar */}
        <header className="relative z-10 flex items-center justify-between border-b border-zinc-200/70 bg-white/80 px-4 py-3 backdrop-blur-xs md:border-b-0 md:bg-transparent md:px-6 md:py-4">
          <div className="flex rounded-full border border-zinc-200 bg-white/95 p-0.5 text-[11px] font-medium shadow-xs">
            <button
              type="button"
              disabled={isActive}
              onClick={() => setTransportMode('webrtc')}
              className={cn(
                'rounded-full px-2.5 py-0.5 transition',
                transportMode === 'webrtc'
                  ? 'bg-zinc-900 text-white'
                  : 'text-zinc-500 hover:text-zinc-800',
                isActive && 'cursor-not-allowed opacity-60'
              )}
            >
              WebRTC
            </button>
            <button
              type="button"
              disabled={isActive}
              onClick={() => setTransportMode('wss')}
              className={cn(
                'rounded-full px-2.5 py-0.5 transition',
                transportMode === 'wss'
                  ? 'bg-zinc-900 text-white'
                  : 'text-zinc-500 hover:text-zinc-800',
                isActive && 'cursor-not-allowed opacity-60'
              )}
            >
              WSS
            </button>
          </div>

          {/* Mobile Mode Switcher: Orb | Chat (inside same sharp-cornered rectangle) */}
          <div className="flex items-center gap-1 border border-zinc-200 bg-white p-0.5 md:hidden">
            <button
              type="button"
              onClick={() => setMobileView('orb')}
              className={cn(
                'flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium transition',
                mobileView === 'orb'
                  ? 'bg-zinc-900 text-white'
                  : 'text-zinc-500 hover:text-zinc-900'
              )}
            >
              <Sparkles className="h-3.5 w-3.5" />
              Orb
            </button>
            <button
              type="button"
              onClick={() => setMobileView('chat')}
              className={cn(
                'flex items-center gap-1.5 px-2.5 py-1 text-xs font-medium transition',
                mobileView === 'chat'
                  ? 'bg-zinc-900 text-white'
                  : 'text-zinc-500 hover:text-zinc-900'
              )}
            >
              <MessageSquare className="h-3.5 w-3.5" />
              Chat
              {transcript.length > 0 && (
                <span className="ml-0.5 text-[10px] tabular-nums opacity-80">
                  ({transcript.length})
                </span>
              )}
            </button>
          </div>
        </header>

        {/* ORB VIEW (Always visible on desktop; visible on mobile when mobileView === 'orb') */}
        <div
          className={cn(
            'relative z-10 flex-1 flex-col items-center justify-center px-6',
            mobileView === 'orb' ? 'flex' : 'hidden md:flex'
          )}
        >
          <h1 className="mb-8 text-center text-xl font-medium tracking-tight text-zinc-900">
            AU Bank Voice Agent
          </h1>

          {error && (
            <div className="mb-6 max-w-sm rounded-xl border border-red-200 bg-red-50 px-4 py-2.5 text-center text-xs text-red-700">
              {error}
            </div>
          )}

          {/* Centered Orb with Floating Action Pill */}
          <div className="relative flex h-56 w-56 items-center justify-center">
            <Orb
              className="h-56 w-56"
              colors={orbColors}
              agentState={orbState}
              getInputVolume={() => (isListening ? 0.5 : 0.1)}
              getOutputVolume={() => (isSpeaking ? audioLevel / 100 : 0.1)}
              seed={17}
            />

            <div className="absolute inset-0 flex items-center justify-center">
              {!isActive ? (
                <button
                  type="button"
                  onClick={handleStart}
                  className="rounded-full border-2 border-zinc-900 bg-white/95 px-6 py-2.5 text-sm font-medium text-zinc-900 shadow-md transition hover:scale-105 hover:bg-white active:scale-95"
                >
                  Start Speaking
                </button>
              ) : (
                <div className="flex items-center gap-2 rounded-full border border-zinc-200 bg-white/95 px-3 py-1.5 shadow-md backdrop-blur-xs">
                  <button
                    type="button"
                    onClick={handleToggleMute}
                    aria-label={isMuted ? 'Unmute microphone' : 'Mute microphone'}
                    className={cn(
                      'flex h-8 w-8 items-center justify-center rounded-full transition',
                      isMuted
                        ? 'bg-amber-100 text-amber-700'
                        : 'bg-zinc-100 text-zinc-700 hover:bg-zinc-200'
                    )}
                  >
                    {isMuted ? (
                      <MicOff className="h-4 w-4" />
                    ) : (
                      <Mic className="h-4 w-4" />
                    )}
                  </button>

                  <div className="w-20">
                    <LiveWaveform
                      mode="static"
                      active={isActive && !isMuted && !isSpeaking}
                      processing={isActive && isSpeaking}
                      barWidth={3}
                      barHeight={4}
                      barGap={2}
                      barColor={isSpeaking ? '#2563eb' : '#10b981'}
                      height={24}
                      fadeEdges={true}
                    />
                  </div>

                  <span className="text-[11px] font-medium tabular-nums text-zinc-500">
                    {formatDuration(elapsedSeconds)}
                  </span>

                  <button
                    type="button"
                    onClick={handleStop}
                    aria-label="End voice call"
                    className="flex h-8 w-8 items-center justify-center rounded-full bg-red-50 text-red-600 transition hover:bg-red-100 active:scale-95"
                  >
                    <Phone className="h-4 w-4 rotate-[135deg]" />
                  </button>
                </div>
              )}
            </div>
          </div>

          <p className="mt-8 text-center text-sm text-zinc-500">
            {agentState === AgentState.CONNECTING
              ? 'Connecting to AU Bank Voice Agent...'
              : isSpeaking
                ? 'Agent is speaking...'
                : isActive
                  ? isMuted
                    ? 'Microphone muted'
                    : 'Listening — speak anytime'
                  : 'Press Start Speaking to start a call.'}
          </p>

          {/* Centered Show Chat button below the caption */}
          <button
            type="button"
            onClick={() => {
              if (window.innerWidth < 768) {
                setMobileView('chat');
              } else {
                setChatOpen((prev) => !prev);
              }
            }}
            className="mt-4 flex items-center gap-2 rounded-full border border-zinc-200 bg-white/95 px-4 py-1.5 text-xs font-medium text-zinc-800 shadow-xs backdrop-blur-xs transition hover:bg-zinc-50"
          >
            <MessageSquare className="h-3.5 w-3.5" />
            <span className="md:hidden">Show Chat</span>
            <span className="hidden md:inline">
              {chatOpen ? 'Hide Chat' : 'Show Chat'}
            </span>
            {transcript.length > 0 && (
              <span className="rounded-full bg-zinc-100 px-1.5 py-0.5 text-[10px] tabular-nums text-zinc-600">
                {transcript.length}
              </span>
            )}
          </button>
        </div>

        {/* MOBILE CHAT VIEW (Inside same sharp-cornered rectangle when mobileView === 'chat') */}
        {mobileView === 'chat' && (
          <div className="relative z-10 flex flex-1 flex-col overflow-hidden bg-white md:hidden">
            <MessageScrollerProvider autoScroll>
              <MessageScroller className="flex-1">
                <MessageScrollerViewport className="px-4 py-4">
                  <MessageScrollerContent className="gap-4">
                    {transcript.length === 0 ? (
                      <div className="flex flex-col items-center justify-center py-20 text-center">
                        <p className="text-sm text-zinc-400">
                          Conversation transcript will appear here.
                        </p>
                      </div>
                    ) : (
                      transcript.map((item) => (
                        <MessageScrollerItem
                          key={item.id}
                          messageId={String(item.id)}
                          scrollAnchor={item.role === 'user'}
                        >
                          <Message align={item.role === 'user' ? 'end' : 'start'}>
                            <MessageContent
                              className={
                                item.role === 'user' ? 'items-end' : 'items-start'
                              }
                            >
                              {item.role === 'user' ? (
                                <Bubble
                                  align="end"
                                  variant="muted"
                                  className="shadow-none"
                                >
                                  <BubbleContent>{item.content}</BubbleContent>
                                </Bubble>
                              ) : (
                                <Response className="max-w-[95%] overflow-x-auto font-[family-name:var(--font-figtree)] text-[13.5px] leading-relaxed text-zinc-800 [&_table]:my-2 [&_table]:w-full [&_table]:border-collapse [&_table]:text-xs [&_td]:border [&_td]:border-zinc-200 [&_td]:px-2.5 [&_td]:py-1.5 [&_th]:border [&_th]:border-zinc-200 [&_th]:bg-zinc-50 [&_th]:px-2.5 [&_th]:py-1.5 [&_th]:text-left [&_th]:font-semibold">
                                  {item.content}
                                </Response>
                              )}
                            </MessageContent>
                          </Message>
                        </MessageScrollerItem>
                      ))
                    )}
                  </MessageScrollerContent>
                </MessageScrollerViewport>
                <MessageScrollerButton />
              </MessageScroller>
            </MessageScrollerProvider>

            {isActive && (
              <div className="flex items-center justify-between border-t border-zinc-200 bg-white px-4 py-3">
                <button
                  type="button"
                  onClick={handleToggleMute}
                  className={cn(
                    'flex h-10 w-10 items-center justify-center rounded-full transition',
                    isMuted
                      ? 'bg-amber-100 text-amber-700'
                      : 'bg-zinc-100 text-zinc-700'
                  )}
                >
                  {isMuted ? (
                    <MicOff className="h-4 w-4" />
                  ) : (
                    <Mic className="h-4 w-4" />
                  )}
                </button>
                <span className="text-xs font-medium tabular-nums text-zinc-500">
                  {formatDuration(elapsedSeconds)}
                </span>
                <button
                  type="button"
                  onClick={handleStop}
                  className="flex h-10 w-10 items-center justify-center rounded-full bg-red-50 text-red-600"
                >
                  <Phone className="h-4 w-4 rotate-[135deg]" />
                </button>
              </div>
            )}
          </div>
        )}

        <div className="hidden h-6 md:block" />
      </section>

      {/* Desktop Closeable Side Chat Panel */}
      {chatOpen && (
        <aside className="hidden flex-col border-l border-zinc-200 bg-white md:flex md:w-[440px] lg:w-[480px]">
          <header className="flex items-center justify-between border-b border-zinc-200 px-5 py-4">
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-semibold text-zinc-900">Transcript</h2>
              <span
                className={cn(
                  'rounded-full px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide',
                  isSpeaking
                    ? 'bg-blue-50 text-blue-700'
                    : isActive
                      ? 'bg-emerald-50 text-emerald-700'
                      : 'bg-zinc-100 text-zinc-500'
                )}
              >
                {agentState}
              </span>
            </div>

            <div className="flex items-center gap-1">
              {transcript.length > 0 && !isActive && (
                <button
                  type="button"
                  onClick={() => setTranscript([])}
                  aria-label="Clear conversation"
                  className="rounded-full p-1.5 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700"
                >
                  <RotateCcw className="h-4 w-4" />
                </button>
              )}
              <button
                type="button"
                onClick={() => setChatOpen(false)}
                aria-label="Close chat panel"
                className="rounded-full p-1.5 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </header>

          <MessageScrollerProvider autoScroll>
            <MessageScroller className="flex-1">
              <MessageScrollerViewport className="px-5 py-4">
                <MessageScrollerContent className="gap-4">
                  {transcript.length === 0 ? (
                    <div className="flex flex-col items-center justify-center py-24 text-center">
                      <p className="text-sm text-zinc-400">
                        Conversation transcript will appear here.
                      </p>
                    </div>
                  ) : (
                    transcript.map((item) => (
                      <MessageScrollerItem
                        key={item.id}
                        messageId={String(item.id)}
                        scrollAnchor={item.role === 'user'}
                      >
                        <Message align={item.role === 'user' ? 'end' : 'start'}>
                          <MessageContent
                            className={
                              item.role === 'user' ? 'items-end' : 'items-start'
                            }
                          >
                            {item.role === 'user' ? (
                              <Bubble
                                align="end"
                                variant="muted"
                                className="shadow-none"
                              >
                                <BubbleContent>{item.content}</BubbleContent>
                              </Bubble>
                            ) : (
                              <Response className="max-w-[95%] overflow-x-auto font-[family-name:var(--font-figtree)] text-[13.5px] leading-relaxed text-zinc-800 [&_table]:my-2 [&_table]:w-full [&_table]:border-collapse [&_table]:text-xs [&_td]:border [&_td]:border-zinc-200 [&_td]:px-2.5 [&_td]:py-1.5 [&_th]:border [&_th]:border-zinc-200 [&_th]:bg-zinc-50 [&_th]:px-2.5 [&_th]:py-1.5 [&_th]:text-left [&_th]:font-semibold">
                                {item.content}
                              </Response>
                            )}
                          </MessageContent>
                        </Message>
                      </MessageScrollerItem>
                    ))
                  )}
                </MessageScrollerContent>
              </MessageScrollerViewport>
              <MessageScrollerButton />
            </MessageScroller>
          </MessageScrollerProvider>
        </aside>
      )}
    </div>
  );
}
