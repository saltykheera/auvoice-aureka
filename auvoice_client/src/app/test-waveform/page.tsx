'use client';

import { useEffect, useState } from 'react';
import dynamic from 'next/dynamic';
import { Mic, MicOff, Phone } from 'lucide-react';
import { AgentState } from 'sarvam-conv-ai-sdk/browser';
import { Bubble, BubbleContent } from '@/components/ui/bubble';
import { LiveWaveform } from '@/components/ui/live-waveform';
import { Message, MessageContent } from '@/components/ui/message';
import {
  MessageScroller,
  MessageScrollerContent,
  MessageScrollerItem,
  MessageScrollerProvider,
  MessageScrollerViewport,
} from '@/components/ui/message-scroller';
import { Response } from '@/components/ui/response';
import { cn } from '@/lib/utils';

const DualTrackWaveform = dynamic(
  () => import('@/components/DualTrackWaveform').then((m) => m.DualTrackWaveform),
  { ssr: false }
);

const SAMPLE_STREAM =
  'Namaste! Welcome to **AU Bank** customer care. I can help you with:\n\n- Savings & FD interest rates\n- Account balance & recent transactions\n- Credit card & loan inquiries\n\nHow may I assist you today?';

export default function TestWaveformPage() {
  const [agentState, setAgentState] = useState<AgentState>(AgentState.LISTENING);
  const [isMuted, setIsMuted] = useState(false);
  const [audioLevel, setAudioLevel] = useState(0);
  const [streamedText, setStreamedText] = useState('');
  const [isStreaming, setIsStreaming] = useState(false);

  const isActive = agentState !== AgentState.IDLE;
  const isSpeaking = agentState === AgentState.SPEAKING;

  useEffect(() => {
    if (!isSpeaking) {
      setAudioLevel(0);
      return;
    }
    const id = window.setInterval(() => {
      setAudioLevel(Math.round(35 + Math.random() * 60));
    }, 120);
    return () => window.clearInterval(id);
  }, [isSpeaking]);

  useEffect(() => {
    if (!isStreaming) return;
    setStreamedText('');
    setAgentState(AgentState.SPEAKING);
    let idx = 0;
    const id = window.setInterval(() => {
      idx += 3;
      setStreamedText(SAMPLE_STREAM.slice(0, idx));
      if (idx >= SAMPLE_STREAM.length) {
        window.clearInterval(id);
        setIsStreaming(false);
        setAgentState(AgentState.LISTENING);
      }
    }, 30);
    return () => window.clearInterval(id);
  }, [isStreaming]);

  return (
    <div className="relative flex min-h-[100dvh] w-full items-center justify-center bg-white lg:justify-end lg:pr-12 xl:pr-20">
      <DualTrackWaveform
        agentState={agentState}
        audioLevel={audioLevel}
        isMuted={isMuted}
      />

      <div className="relative z-10 flex h-[100dvh] w-full max-w-[420px] flex-col overflow-hidden bg-white sm:h-[min(840px,calc(100dvh-2rem))] sm:rounded-[32px] sm:border sm:border-zinc-200 sm:shadow-2xl">
        <header className="flex items-center justify-between border-b border-zinc-100 px-5 py-4">
          <h1 className="text-base font-medium text-zinc-900">
            Waveform & Response Test
          </h1>
          <span className="rounded-full bg-zinc-100 px-2.5 py-0.5 text-[11px] font-medium uppercase text-zinc-600">
            {agentState}
          </span>
        </header>

        <div className="flex flex-wrap justify-center gap-1.5 border-b border-zinc-100 px-4 py-3">
          {[
            { label: 'Idle', state: AgentState.IDLE },
            { label: 'Listening', state: AgentState.LISTENING },
            { label: 'Speaking', state: AgentState.SPEAKING },
          ].map((item) => (
            <button
              key={item.label}
              type="button"
              onClick={() => {
                setIsStreaming(false);
                setAgentState(item.state);
              }}
              className={cn(
                'rounded-full px-3 py-1 text-xs font-medium transition',
                agentState === item.state
                  ? 'bg-zinc-900 text-white'
                  : 'bg-zinc-100 text-zinc-700 hover:bg-zinc-200'
              )}
            >
              {item.label}
            </button>
          ))}
          <button
            type="button"
            onClick={() => setIsStreaming(true)}
            className="rounded-full bg-blue-600 px-3 py-1 text-xs font-medium text-white transition hover:bg-blue-700"
          >
            Test Stream
          </button>
        </div>

        <MessageScrollerProvider autoScroll>
          <MessageScroller>
            <MessageScrollerViewport className="px-5 py-4">
              <MessageScrollerContent className="gap-4">
                <MessageScrollerItem messageId="test-user" scrollAnchor>
                  <Message align="end">
                    <MessageContent className="items-end">
                      <Bubble align="end" variant="muted" className="shadow-none">
                        <BubbleContent>
                          What services can AU Bank help me with?
                        </BubbleContent>
                      </Bubble>
                    </MessageContent>
                  </Message>
                </MessageScrollerItem>

                <MessageScrollerItem messageId="test-bot">
                  <Message align="start">
                    <MessageContent className="items-start">
                      <Response className="max-w-[92%] font-[family-name:var(--font-figtree)] text-[13.5px] leading-relaxed text-zinc-800">
                        {streamedText || SAMPLE_STREAM}
                      </Response>
                    </MessageContent>
                  </Message>
                </MessageScrollerItem>
              </MessageScrollerContent>
            </MessageScrollerViewport>
          </MessageScroller>
        </MessageScrollerProvider>

        <footer className="px-4 pb-5 pt-3">
          {!isActive ? (
            <div className="flex items-center justify-center">
              <button
                type="button"
                onClick={() => setAgentState(AgentState.LISTENING)}
                className="flex h-14 w-14 items-center justify-center rounded-full bg-emerald-500 text-white shadow-lg shadow-emerald-500/30 transition hover:scale-105 hover:bg-emerald-600 active:scale-95"
              >
                <Phone className="h-6 w-6" />
              </button>
            </div>
          ) : (
            <div className="flex items-center gap-2.5">
              <button
                type="button"
                onClick={() => setIsMuted((m) => !m)}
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
                  00:12
                </span>
              </div>

              <button
                type="button"
                onClick={() => {
                  setIsStreaming(false);
                  setAgentState(AgentState.IDLE);
                }}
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
