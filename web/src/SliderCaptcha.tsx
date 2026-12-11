import { useCallback, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent, PointerEvent, Ref } from "react";
import { styles } from "./styles";
import { captchaErrorMessage, postCaptchaJSON, verifyAnswer } from "./client";

export interface SliderCaptchaHandle {
  /** Cancel the current attempt and request a new puzzle. */
  reset(): void;
}

export interface SliderCaptchaProps {
  ref?: Ref<SliderCaptchaHandle>;
  /** Base URL where the host mounted the captcha routes. */
  endpoint: string;
  /** Must match the action required by the protected route. */
  action: string;
  /** Receives the single-use token to pass to client.tokenHeaders. */
  onSuccess: (token: string) => void;
  /** Clear the host's token when the component starts fetching a challenge. */
  onReset?: () => void;
}

interface Puzzle {
  id: string; background: string; piece: string;
  width: number; height: number; pieceSize: number; pieceY: number;
}
// x/y are relative displacement in original image pixels. t is milliseconds since input began.
type TracePoint = { x: number; y: number; t: number };
const maxTracePoints = 256;
type SliderStatus = "loading" | "ready" | "active" | "checking" | "passed" | "error";
type Gesture = {
  pointerId: number | null; clientStartX: number; clientStartY: number; startedAtMs: number;
  xScale: number; yScale: number; points: TracePoint[];
};

function recordTracePoint(activeGesture: Gesture, x: number, y: number) {
  const elapsedMs = Math.round(performance.now() - activeGesture.startedAtMs);
  const sample = { x: Math.round(x * 10) / 10, y: Math.round(y * 10) / 10, t: elapsedMs };
  const previous = activeGesture.points[activeGesture.points.length - 1];
  if (elapsedMs === previous.t) {
    if (activeGesture.points.length > 1) activeGesture.points[activeGesture.points.length - 1] = sample;
    return;
  }
  // Downsample long gestures to fit the server's limit while preserving the origin.
  if (activeGesture.points.length >= maxTracePoints) activeGesture.points = activeGesture.points.filter((_, i) => i % 2 === 0);
  activeGesture.points.push(sample);
}

const statusLabels: Record<SliderStatus, string> = {
  loading: "正在加载拼图…", ready: "将拼块对准图中的缺口", active: "对准缺口后松开",
  checking: "正在验证…", passed: "验证通过", error: "请换一张拼图再试",
};

export function SliderCaptcha({ ref, endpoint, action, onSuccess, onReset }: SliderCaptchaProps) {
  const [puzzle, setPuzzle] = useState<Puzzle | null>(null);
  const [status, setStatus] = useState<SliderStatus>("loading");
  const [message, setMessage] = useState("");
  const [pieceOffsetX, setPieceOffsetX] = useState(0);
  const [refreshCount, setRefreshCount] = useState(0);
  const [expiresAtMs, setExpiresAtMs] = useState(0);
  const requestController = useRef<AbortController | null>(null);
  const gestureRef = useRef<Gesture | null>(null);
  const railRef = useRef<HTMLDivElement>(null);
  const callbacks = useRef({ onSuccess, onReset });
  useLayoutEffect(() => { callbacks.current = { onSuccess, onReset }; });
  const baseURL = endpoint.replace(/\/+$/, "");
  const reset = useCallback(() => {
    requestController.current?.abort();
    gestureRef.current = null;
    setRefreshCount(r => r + 1);
  }, []);
  useImperativeHandle(ref, () => ({ reset }), [reset]);

  useLayoutEffect(() => {
    const controller = new AbortController();
    requestController.current = controller;
    gestureRef.current = null;
    setPuzzle(null); setPieceOffsetX(0); setMessage(""); setStatus("loading");
    callbacks.current.onReset?.();
    postCaptchaJSON<Puzzle>(baseURL + "/challenge", { action }, controller.signal).then(result => {
      if (!controller.signal.aborted) {
        setPuzzle(result.data); setExpiresAtMs(result.expiresAtMs); setStatus("ready");
      }
    }, error => {
      if (!controller.signal.aborted) {
        setMessage(captchaErrorMessage(error, "拼图加载失败，请点「换一张」重试"));
        setStatus("error");
      }
    });
    return () => { controller.abort(); gestureRef.current = null; };
  }, [baseURL, action, refreshCount]);

  useEffect(() => {
    if (status !== "ready" && status !== "active" && status !== "passed") return;
    let timer: number;
    function checkExpiry() {
      window.clearTimeout(timer);
      const remainingMs = expiresAtMs - Date.now();
      if (remainingMs > 0) {
        timer = window.setTimeout(checkExpiry, Math.min(remainingMs, 2_147_483_647));
      } else if (status === "passed") {
        reset();
      } else {
        gestureRef.current = null;
        setPieceOffsetX(0); setMessage("拼图已过期，请换一张"); setStatus("error");
      }
    }
    checkExpiry();
    document.addEventListener("visibilitychange", checkExpiry);
    window.addEventListener("pageshow", checkExpiry);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", checkExpiry);
      window.removeEventListener("pageshow", checkExpiry);
    };
  }, [status, expiresAtMs, reset]);

  function beginGesture(pointerId: number | null, x: number, y: number, handle: HTMLElement) {
    if (!puzzle || !railRef.current || status !== "ready" || gestureRef.current) return;
    const rail = railRef.current.getBoundingClientRect();
    gestureRef.current = {
      pointerId, clientStartX: x, clientStartY: y, startedAtMs: performance.now(),
      xScale: (puzzle.width - puzzle.pieceSize) / Math.max(1, rail.width - handle.getBoundingClientRect().width),
      yScale: puzzle.width / rail.width, points: [{ x: 0, y: 0, t: 0 }],
    };
    setStatus("active");
  }

  function updatePointer(e: PointerEvent<HTMLButtonElement>) {
    const activeGesture = gestureRef.current;
    if (!puzzle || !activeGesture || activeGesture.pointerId !== e.pointerId) return;
    const x = Math.max(0, Math.min(puzzle.width - puzzle.pieceSize, (e.clientX - activeGesture.clientStartX) * activeGesture.xScale));
    recordTracePoint(activeGesture, x, (e.clientY - activeGesture.clientStartY) * activeGesture.yScale);
    setPieceOffsetX(x);
  }

  async function submitAnswer() {
    const activeGesture = gestureRef.current;
    const controller = requestController.current;
    if (!activeGesture || !puzzle || !controller) return;
    gestureRef.current = null;
    setStatus("checking");
    let result: Awaited<ReturnType<typeof verifyAnswer>>;
    try {
      result = await verifyAnswer(baseURL, puzzle.id, {
        x: activeGesture.points[activeGesture.points.length - 1].x, trace: activeGesture.points,
      }, controller.signal);
    } catch (error) {
      if (!controller.signal.aborted) {
        setMessage(captchaErrorMessage(error, "暂时无法完成验证，请换一张再试"));
        setStatus("error");
      }
      return;
    }
    if (controller.signal.aborted) return;
    if (Date.now() >= result.expiresAtMs) { reset(); return; }
    setExpiresAtMs(result.expiresAtMs);
    setStatus("passed");
    callbacks.current.onSuccess(result.token);
  }

  function cancelGesture() {
    if (gestureRef.current) { gestureRef.current = null; setPieceOffsetX(0); setStatus("ready"); }
  }

  function handleKeyDown(e: KeyboardEvent<HTMLButtonElement>) {
    if (!puzzle || (status !== "ready" && status !== "active") || gestureRef.current?.pointerId != null) return;
    if (e.key === "Escape") { e.preventDefault(); cancelGesture(); return; }
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      const activeGesture = gestureRef.current;
      if (activeGesture) { recordTracePoint(activeGesture, activeGesture.points[activeGesture.points.length - 1].x, 0); void submitAnswer(); }
      return;
    }
    if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
    e.preventDefault();
    if (!gestureRef.current) beginGesture(null, 0, 0, e.currentTarget);
    const activeGesture = gestureRef.current;
    if (!activeGesture) return;
    const step = (e.shiftKey ? 10 : 2) * (e.key === "ArrowRight" ? 1 : -1);
    const x = Math.max(0, Math.min(puzzle.width - puzzle.pieceSize, pieceOffsetX + step));
    recordTracePoint(activeGesture, x, 0); setPieceOffsetX(x);
  }

  const maxX = puzzle ? puzzle.width - puzzle.pieceSize : 1;
  const progress = pieceOffsetX / maxX;
  return <section className="sieve-slider" aria-label="滑块拼图验证">
    <style>{styles}</style>
    <div className="sieve-scene" style={{ aspectRatio: puzzle ? puzzle.width + "/" + puzzle.height : "320/172" }}>
      {puzzle && <>
        <img className="sieve-land" src={puzzle.background} alt="带缺口的拼图底图" draggable={false} />
        <img className="sieve-piece" src={puzzle.piece} alt="" draggable={false} style={{
          width: puzzle.pieceSize / puzzle.width * 100 + "%",
          left: pieceOffsetX / puzzle.width * 100 + "%", top: puzzle.pieceY / puzzle.height * 100 + "%",
        }} />
      </>}
    </div>
    <div className="sieve-rail" ref={railRef}>
      {status === "ready" && <span className="sieve-hint" aria-hidden="true">向右拖动滑块</span>}
      <button type="button" className="sieve-thumb" role="slider" aria-label="拼块位置"
        aria-description="用左右方向键移动拼块，按住 Shift 可加大步幅。按回车键验证，按 Esc 回到起点。"
        aria-valuemin={0} aria-valuemax={maxX} aria-valuenow={Math.round(pieceOffsetX)}
        disabled={status !== "ready" && status !== "active"}
        style={{ left: "calc(" + progress * 100 + "% - " + progress * 44 + "px)" }}
        onPointerDown={e => {
          if (!e.isPrimary || e.button !== 0 || gestureRef.current) return;
          beginGesture(e.pointerId, e.clientX, e.clientY, e.currentTarget);
          e.currentTarget.setPointerCapture(e.pointerId);
        }}
        onPointerMove={updatePointer} onPointerUp={e => {
          if (gestureRef.current?.pointerId === e.pointerId) { updatePointer(e); void submitAnswer(); }
        }}
        onLostPointerCapture={cancelGesture} onPointerCancel={cancelGesture}
        onKeyDown={handleKeyDown} onBlur={() => { if (gestureRef.current?.pointerId === null) cancelGesture(); }}>
        <svg aria-hidden="true" width="22" height="22" viewBox="0 0 24 24" fill="none"
          stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <path d="M5 6l6 6-6 6M13 6l6 6-6 6" />
        </svg>
      </button>
    </div>
    <div className="sieve-footer">
      <span role="status">{message || (status === "active" && gestureRef.current?.pointerId === null ? "方向键微调，对准后按回车验证" : statusLabels[status])}</span>
      <button type="button" className="sieve-refresh" onClick={reset}>换一张</button>
    </div>
  </section>;
}

