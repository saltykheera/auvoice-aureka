'use client';

import { useEffect, useRef } from 'react';
import { AgentState } from 'sarvam-conv-ai-sdk/browser';
import { Orb } from './ui/orb';

interface DualTrackWaveformProps {
  agentState: AgentState;
  audioLevel: number;
  isMuted: boolean;
}

const MAX_HISTORY = 260;
const BAR_WIDTH = 1.5;
const BAR_GAP = 2.5;
const BAR_STEP = BAR_WIDTH + BAR_GAP;
const PLAYHEAD_RIGHT_MARGIN = 24;

export function DualTrackWaveform({
  agentState,
  audioLevel,
  isMuted,
}: DualTrackWaveformProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const wrapperRef = useRef<HTMLDivElement | null>(null);
  const stateRef = useRef({ agentState, audioLevel, isMuted });

  useEffect(() => {
    stateRef.current = { agentState, audioLevel, isMuted };
  }, [agentState, audioLevel, isMuted]);

  useEffect(() => {
    const canvas = canvasRef.current;
    const wrapper = wrapperRef.current;
    if (!canvas || !wrapper) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    const userHistory = new Array<number>(MAX_HISTORY).fill(0.06);
    const botHistory = new Array<number>(MAX_HISTORY).fill(0.06);
    let animId = 0;
    let lastTime = performance.now();
    let scrollOffset = 0;
    let phase = 0;

    const resize = () => {
      const rect = wrapper.getBoundingClientRect();
      const dpr = window.devicePixelRatio || 1;
      canvas.width = Math.floor(rect.width * dpr);
      canvas.height = Math.floor(rect.height * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    };

    resize();
    const ro = new ResizeObserver(resize);
    ro.observe(wrapper);

    const draw = (now: number) => {
      animId = requestAnimationFrame(draw);
      const dt = Math.min(0.05, (now - lastTime) / 1000);
      lastTime = now;

      phase += dt * 4.5;
      scrollOffset += dt * 72;

      const { agentState: st, audioLevel: lvl, isMuted: muted } = stateRef.current;
      const isSpeaking = st === AgentState.SPEAKING;
      const isListening =
        st === AgentState.LISTENING || st === AgentState.CONNECTED;

      while (scrollOffset >= BAR_STEP) {
        scrollOffset -= BAR_STEP;

        let nextUser = 0.06 + Math.abs(Math.sin(phase * 0.6)) * 0.05;
        let nextBot = 0.06 + Math.abs(Math.cos(phase * 0.5)) * 0.05;

        if (isListening && !muted) {
          nextUser = 0.15 + Math.abs(Math.sin(phase * 1.9)) * 0.45 + Math.random() * 0.2;
        }
        if (isSpeaking) {
          const amp = Math.max(0.2, Math.min(1, lvl / 100));
          nextBot = 0.18 + amp * (0.55 + Math.random() * 0.35);
        }

        userHistory.push(Math.min(1, nextUser));
        if (userHistory.length > MAX_HISTORY) userHistory.shift();

        botHistory.push(Math.min(1, nextBot));
        if (botHistory.length > MAX_HISTORY) botHistory.shift();
      }

      const rect = wrapper.getBoundingClientRect();
      const width = rect.width;
      const height = rect.height;
      ctx.clearRect(0, 0, width, height);

      const visibleBars = Math.min(
        MAX_HISTORY,
        Math.floor((width - PLAYHEAD_RIGHT_MARGIN - 12) / BAR_STEP)
      );
      const startIndex = MAX_HISTORY - visibleBars;
      const topTrackY = height * 0.3;
      const bottomTrackY = height * 0.72;
      const maxBarHeight = height * 0.28;
      const playheadX = width - PLAYHEAD_RIGHT_MARGIN;

      // Draw thin horizontal baselines for both tracks
      ctx.strokeStyle = '#e4e4e7';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(8, topTrackY);
      ctx.lineTo(playheadX + 12, topTrackY);
      ctx.moveTo(8, bottomTrackY);
      ctx.lineTo(playheadX + 12, bottomTrackY);
      ctx.stroke();

      // Draw thin waveform bars (Agent on top, User on bottom)
      for (let i = 0; i < visibleBars; i++) {
        const x = 8 + i * BAR_STEP - scrollOffset;
        if (x < 8 || x > playheadX - BAR_WIDTH) continue;

        const uVal = userHistory[startIndex + i];
        const bVal = botHistory[startIndex + i];

        if (bVal > 0.12) {
          const bH = Math.max(2, bVal * maxBarHeight);
          ctx.fillStyle = '#B8D5E4';
          ctx.fillRect(x, topTrackY - bH / 2, BAR_WIDTH, bH);
        }

        if (uVal > 0.12) {
          const uH = Math.max(2, uVal * maxBarHeight);
          ctx.fillStyle = '#AACABC';
          ctx.fillRect(x, bottomTrackY - uH / 2, BAR_WIDTH, uH);
        }
      }

      // Draw vertical playhead line with top and bottom end-caps
      const capTop = height * 0.12;
      const capBottom = height * 0.9;
      ctx.strokeStyle = '#a1a1aa';
      ctx.lineWidth = 1.25;
      ctx.beginPath();
      ctx.moveTo(playheadX, capTop);
      ctx.lineTo(playheadX, capBottom);
      ctx.moveTo(playheadX - 3, capTop);
      ctx.lineTo(playheadX + 3, capTop);
      ctx.moveTo(playheadX - 3, capBottom);
      ctx.lineTo(playheadX + 3, capBottom);
      ctx.stroke();
    };

    animId = requestAnimationFrame(draw);
    return () => {
      cancelAnimationFrame(animId);
      ro.disconnect();
    };
  }, []);

  const isSpeaking = agentState === AgentState.SPEAKING;
  const isListening =
    (agentState === AgentState.LISTENING || agentState === AgentState.CONNECTED) &&
    !isMuted;

  return (
    <div className="pointer-events-none fixed inset-0 z-0 hidden bg-white lg:flex lg:items-center lg:pl-12 xl:pl-20">
      <div className="flex w-full max-w-[calc(100vw-480px)] items-center gap-6">
        <div className="flex h-[220px] shrink-0 flex-col justify-between py-10 select-none">
          <div className="flex items-center gap-2.5">
            <Orb
              className="h-8 w-8 shrink-0"
              colors={['#B8D5E4', '#7EB5D6']}
              agentState={isSpeaking ? 'talking' : null}
              getOutputVolume={() => (isSpeaking ? audioLevel / 100 : 0.1)}
              seed={11}
            />
            <span className="text-lg font-medium tracking-tight text-zinc-800">
              Agent
            </span>
          </div>
          <div className="flex items-center gap-2.5">
            <Orb
              className="h-8 w-8 shrink-0"
              colors={['#AACABC', '#78B098']}
              agentState={isListening ? 'listening' : null}
              getInputVolume={() => (isListening ? 0.45 : 0.08)}
              seed={29}
            />
            <span className="text-lg font-medium tracking-tight text-zinc-800">
              User
            </span>
          </div>
        </div>

        <div ref={wrapperRef} className="h-[220px] flex-1 overflow-hidden">
          <canvas ref={canvasRef} className="block h-full w-full" />
        </div>
      </div>
    </div>
  );
}
