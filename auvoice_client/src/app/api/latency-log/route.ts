import { appendFile, mkdir } from 'node:fs/promises';
import path from 'node:path';
import { NextResponse } from 'next/server';

export const preferredRegion = 'bom1';

export async function POST(req: Request) {
  try {
    const body = await req.json();
    const logDir = path.join(process.cwd(), 'logs');
    const logFile = path.join(logDir, 'voice-latency.log');

    await mkdir(logDir, { recursive: true });
    const line = `${new Date().toISOString()} | ${body.event} | ${body.ms}ms${
      body.note ? ` | ${body.note}` : ''
    }\n`;
    await appendFile(logFile, line, 'utf8');

    return NextResponse.json({ ok: true });
  } catch (err) {
    return NextResponse.json(
      { ok: false, error: err instanceof Error ? err.message : 'Failed to write log' },
      { status: 500 }
    );
  }
}
