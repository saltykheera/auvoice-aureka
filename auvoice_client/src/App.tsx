'use client';

import { useEffect, useRef, useState } from 'react';
import { Mic, MicOff, Phone, RotateCcw } from 'lucide-react';
import {
  AgentState,
  BrowserAudioInterface,
  ConversationAgent,
  InteractionType,
} from 'sarvam-conv-ai-sdk/browser';
import { Bubble, BubbleContent } from './components/ui/bubble';
import { Message, MessageContent } from './components/ui/message';
import {
  MessageScroller,
  MessageScrollerButton,
  MessageScrollerContent,
  MessageScrollerItem,
  MessageScrollerProvider,
  MessageScrollerViewport,
} from './components/ui/message-scroller';
import dynamic from 'next/dynamic';
import { LiveWaveform } from './components/ui/live-waveform';
import { Response } from './components/ui/response';
import { cn } from './lib/utils';

const DualTrackWaveform = dynamic(
  () => import('./components/DualTrackWaveform').then((m) => m.DualTrackWaveform),
  { ssr: false }
);

interface TranscriptItem {
  id: number;
  role: 'user' | 'bot' | 'log';
  content: string;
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

const API_KEY = process.env.NEXT_PUBLIC_SARVAM_API_KEY || '';
const ORG_ID = process.env.NEXT_PUBLIC_SARVAM_ORG_ID || '';
const WORKSPACE_ID = process.env.NEXT_PUBLIC_SARVAM_WORKSPACE_ID || '';
const APP_ID = process.env.NEXT_PUBLIC_SARVAM_APP_ID || '';

function formatDuration(seconds: number) {
  const mins = Math.floor(seconds / 60);
  const secs = seconds % 60;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

export default function App() {
  const agentRef = useRef<ConversationAgent | null>(null);
  const nextIdRef = useRef(1);
  const connectStartRef = useRef<number | null>(null);
  const connectedAtRef = useRef<number | null>(null);
  const lastUserTurnRef = useRef<number | null>(null);

  const [agentState, setAgentState] = useState<AgentState>(AgentState.IDLE);
  const [isMuted, setIsMuted] = useState(false);
  const [audioLevel, setAudioLevel] = useState(0);
  const [elapsedSeconds, setElapsedSeconds] = useState(0);
  const [transcript, setTranscript] = useState<TranscriptItem[]>([]);
  const [error, setError] = useState<string | null>(null);

  const isActive =
    agentState !== AgentState.IDLE && agentState !== AgentState.ERROR;
  const isSpeaking = agentState === AgentState.SPEAKING;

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
      if (agentRef.current) {
        void agentRef.current.stop();
        agentRef.current = null;
      }
    };
  }, []);

  const handleStart = async () => {
    setError(null);
    if (!API_KEY || !ORG_ID || !WORKSPACE_ID || !APP_ID) {
      setError('Missing Sarvam environment variables in .env.');
      return;
    }
    connectStartRef.current = performance.now();
    connectedAtRef.current = null;
    lastUserTurnRef.current = null;

    const audioInterface = new BrowserAudioInterface(16000);
    const agent = new ConversationAgent({
      apiKey: API_KEY,
      config: {
        org_id: ORG_ID,
        workspace_id: WORKSPACE_ID,
        app_id: APP_ID,
        user_identifier: 'user-1',
        user_identifier_type: 'custom',
        interaction_type: InteractionType.CALL,
        input_sample_rate: 16000,
        output_sample_rate: 16000,
        agent_variables: {
          user_name: 'Modi kumar',
        },
      },
      audioInterface,
      stateCallback: (state) => {
        const now = performance.now();
        if (
          (state === AgentState.CONNECTED || state === AgentState.LISTENING) &&
          connectedAtRef.current === null
        ) {
          connectedAtRef.current = now;
          if (connectStartRef.current !== null) {
            const ms = Math.round(now - connectStartRef.current);
            logLatency('connected', ms, 'sarvam');
            setTranscript((prev) => [
              ...prev,
              { id: nextIdRef.current++, role: 'log', content: `Connected in ${ms} ms` },
            ]);
          }
        } else if (state === AgentState.SPEAKING) {
          if (lastUserTurnRef.current !== null) {
            const ms = Math.round(now - lastUserTurnRef.current);
            logLatency('response_time', ms, 'sarvam user -> bot audio');
            setTranscript((prev) => [
              ...prev,
              { id: nextIdRef.current++, role: 'log', content: `Response time: ${ms} ms` },
            ]);
            lastUserTurnRef.current = null;
          } else if (connectedAtRef.current !== null) {
            const ms = Math.round(now - connectedAtRef.current);
            logLatency('greeting_latency', ms, 'sarvam');
            setTranscript((prev) => [
              ...prev,
              { id: nextIdRef.current++, role: 'log', content: `Greeting latency: ${ms} ms` },
            ]);
            connectedAtRef.current = null;
          }
        }
        setAgentState(state);
      },
      audioLevelCallback: (level) => {
        setAudioLevel(Math.min(100, Math.round(level.rms * 300)));
      },
      eventCallback: async (event) => {
        if (event.type === 'server.event.user_speech_end') {
          lastUserTurnRef.current = performance.now();
        }
      },
      transcriptCallback: async (msg) => {
        const role = String(msg.role).toLowerCase() === 'user' ? 'user' : 'bot';
        setTranscript((prev) => [
          ...prev,
          {
            id: nextIdRef.current++,
            role,
            content: msg.content,
          },
        ]);
      },
      endCallback: async () => {
        setAudioLevel(0);
        setIsMuted(false);
      },
    });

    agentRef.current = agent;
    try {
      await agent.start();
      const connected = await agent.waitForConnect(10);
      if (!connected) {
        setError('Timed out waiting to connect to Sarvam Voice Agent.');
        await agent.stop();
        agentRef.current = null;
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to start voice session.');
      await agent.stop();
      agentRef.current = null;
    }
  };

  const handleStop = async () => {
    if (agentRef.current) {
      await agentRef.current.stop();
      agentRef.current = null;
    }
    setAgentState(AgentState.IDLE);
    setAudioLevel(0);
    setIsMuted(false);
  };

  const handleToggleMute = () => {
    const agent = agentRef.current;
    if (!agent) return;
    if (agent.isMuted()) {
      agent.unmute();
      setIsMuted(false);
    } else {
      agent.mute();
      setIsMuted(true);
    }
  };

  return (
    <div className="relative flex min-h-[100dvh] w-full items-center justify-center bg-white lg:justify-end lg:pr-12 xl:pr-20">
      <DualTrackWaveform
        agentState={agentState}
        audioLevel={audioLevel}
        isMuted={isMuted}
      />
      <div className="relative z-10 flex h-[100dvh] w-full max-w-[420px] flex-col overflow-hidden bg-white sm:h-[min(840px,calc(100dvh-2rem))] sm:rounded-[32px] sm:border sm:border-zinc-200 sm:shadow-2xl">
        <header className="flex items-center justify-between px-5 py-4">
          <h1 className="text-base font-medium text-zinc-900">Voice Agent</h1>
          <div className="flex items-center gap-2">
            <span
              className={cn(
                'rounded-full px-2 py-0.5 text-[11px] font-medium uppercase tracking-wide',
                agentState === AgentState.LISTENING || agentState === AgentState.CONNECTED
                  ? 'bg-emerald-50 text-emerald-700'
                  : agentState === AgentState.SPEAKING
                    ? 'bg-blue-50 text-blue-700'
                    : agentState === AgentState.CONNECTING
                      ? 'bg-amber-50 text-amber-700'
                      : agentState === AgentState.ERROR
                        ? 'bg-red-50 text-red-700'
                        : 'bg-zinc-100 text-zinc-500'
              )}
            >
              {agentState}
            </span>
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
          </div>
        </header>

        {error && (
          <div className="mx-4 mb-2 rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700">
            {error}
          </div>
        )}

        <MessageScrollerProvider autoScroll>
          <MessageScroller>
            <MessageScrollerViewport className="px-5 py-2">
              <MessageScrollerContent className="gap-4">
                {transcript.length === 0 ? (
                  <div className="flex flex-col items-center justify-center py-24 text-center">
                    <p className="text-sm text-zinc-400">
                      Tap the microphone below to start speaking.
                    </p>
                  </div>
                ) : (
                  transcript.map((item) => (
                    <MessageScrollerItem
                      key={item.id}
                      messageId={String(item.id)}
                      scrollAnchor={item.role === 'user'}
                    >
                      {item.role === 'log' ? (
                        <div className="flex justify-center">
                          <span className="rounded-full bg-zinc-100 px-2.5 py-0.5 text-[11px] font-medium tabular-nums text-zinc-500">
                            {item.content}
                          </span>
                        </div>
                      ) : (
                        <Message align={item.role === 'user' ? 'end' : 'start'}>
                          <MessageContent
                            className={item.role === 'user' ? 'items-end' : 'items-start'}
                          >
                            {item.role === 'user' ? (
                              <Bubble align="end" variant="muted" className="shadow-none">
                                <BubbleContent>{item.content}</BubbleContent>
                              </Bubble>
                            ) : (
                              <Response className="max-w-[92%] font-[family-name:var(--font-figtree)] text-[13.5px] leading-relaxed text-zinc-800">
                                {item.content}
                              </Response>
                            )}
                          </MessageContent>
                        </Message>
                      )}
                    </MessageScrollerItem>
                  ))
                )}
              </MessageScrollerContent>
            </MessageScrollerViewport>
            <MessageScrollerButton />
          </MessageScroller>
        </MessageScrollerProvider>

        <footer className="px-4 pb-5 pt-3">
          {!isActive ? (
            <div className="flex items-center justify-center">
              <button
                type="button"
                onClick={handleStart}
                aria-label="Start voice call"
                className="flex h-14 w-14 items-center justify-center rounded-full bg-emerald-500 text-white shadow-lg shadow-emerald-500/30 transition hover:scale-105 hover:bg-emerald-600 active:scale-95"
              >
                <Phone className="h-6 w-6" />
              </button>
            </div>
          ) : (
            <div className="flex items-center gap-2.5">
              <button
                type="button"
                onClick={handleToggleMute}
                aria-label={isMuted ? 'Unmute microphone' : 'Mute microphone'}
                className={cn(
                  'flex h-11 w-11 shrink-0 items-center justify-center rounded-full transition',
                  isMuted
                    ? 'bg-amber-100 text-amber-700'
                    : 'bg-zinc-100 text-zinc-700 hover:bg-zinc-200'
                )}
              >
                {isMuted ? <MicOff className="h-5 w-5" /> : <Mic className="h-5 w-5" />}
              </button>

              <div className="flex h-11 flex-1 items-center gap-3 rounded-full bg-zinc-100 px-4">
                <LiveWaveform
                  mode="static"
                  active={isActive && !isMuted && !isSpeaking}
                  processing={isActive && isSpeaking}
                  barWidth={4}
                  barHeight={6}
                  barGap={2}
                  barColor="#3b82f6"
                  height={32}
                  fadeEdges={true}
                />
                <span className="shrink-0 text-xs font-medium tabular-nums text-zinc-500">
                  {formatDuration(elapsedSeconds)}
                </span>
              </div>

              <button
                type="button"
                onClick={handleStop}
                aria-label="End voice call"
                className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-red-50 text-red-600 transition hover:bg-red-100 active:scale-95"
              >
                <Phone className="h-5 w-5 rotate-[135deg]" />
              </button>
            </div>
          )}
        </footer>
      </div>
    </div>
  );
}
