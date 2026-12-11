import { useCallback, useEffect, useEffectEvent, useImperativeHandle, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent, Ref } from "react";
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
  pointerId: number | "mouse" | null; clientStartX: number; clientStartY: number; startedAtMs: number;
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
  // Compare attempts by identity even when the browser cannot abort fetch.
  const currentRequest = useRef<{ controller?: AbortController } | null>(null);
  const gestureRef = useRef<Gesture | null>(null);
  const railRef = useRef<HTMLDivElement>(null);
  const thumbRef = useRef<HTMLButtonElement>(null);
  const pointerCapture = useRef(false);
  const callbacks = useRef({ onSuccess, onReset });
  useLayoutEffect(() => { callbacks.current = { onSuccess, onReset }; });
  const baseURL = endpoint.replace(/\/+$/, "");
  const reset = useCallback(() => {
    currentRequest.current?.controller?.abort();
    currentRequest.current = null;
    gestureRef.current = null;
    setRefreshCount(r => r + 1);
  }, []);
  useImperativeHandle(ref, () => ({ reset }), [reset]);

  useLayoutEffect(() => {
    const request = { controller: typeof AbortController === "function" ? new AbortController() : undefined };
    currentRequest.current = request;
    gestureRef.current = null;
    setPuzzle(null); setPieceOffsetX(0); setMessage(""); setStatus("loading");
    callbacks.current.onReset?.();
    postCaptchaJSON<Puzzle>(baseURL + "/challenge", { action }, request.controller?.signal).then(result => {
      if (currentRequest.current === request) {
        setPuzzle(result.data); setExpiresAtMs(result.expiresAtMs); setStatus("ready");
      }
    }, error => {
      if (currentRequest.current === request) {
        setMessage(captchaErrorMessage(error, "拼图加载失败，请点「换一张」重试"));
        setStatus("error");
      }
    });
    return () => { currentRequest.current = null; request.controller?.abort(); gestureRef.current = null; };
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

  function beginGesture(pointerId: Gesture["pointerId"], x: number, y: number) {
    if (!puzzle || !railRef.current || !thumbRef.current || status !== "ready" || gestureRef.current) return;
    const rail = railRef.current.getBoundingClientRect();
    gestureRef.current = {
      pointerId, clientStartX: x, clientStartY: y, startedAtMs: performance.now(),
      xScale: (puzzle.width - puzzle.pieceSize) / Math.max(1, rail.width - thumbRef.current.getBoundingClientRect().width),
      yScale: puzzle.width / rail.width, points: [{ x: 0, y: 0, t: 0 }],
    };
    setStatus("active");
    return true;
  }

  function updatePointer(pointerId: Gesture["pointerId"], point: { clientX: number; clientY: number }) {
    const activeGesture = gestureRef.current;
    if (!puzzle || !activeGesture || activeGesture.pointerId !== pointerId) return;
    const x = Math.max(0, Math.min(puzzle.width - puzzle.pieceSize, (point.clientX - activeGesture.clientStartX) * activeGesture.xScale));
    recordTracePoint(activeGesture, x, (point.clientY - activeGesture.clientStartY) * activeGesture.yScale);
    setPieceOffsetX(x);
  }

  function finishPointer(pointerId: Gesture["pointerId"], point: { clientX: number; clientY: number }) {
    if (gestureRef.current?.pointerId !== pointerId) return;
    updatePointer(pointerId, point);
    void submitAnswer();
  }

  function cancelPointer(event: { pointerId: number }) {
    if (pointerCapture.current && event.pointerId === gestureRef.current?.pointerId) cancelGesture();
  }

  async function submitAnswer() {
    const activeGesture = gestureRef.current;
    const request = currentRequest.current;
    if (!activeGesture || !puzzle || !request) return;
    gestureRef.current = null;
    setStatus("checking");
    let result: Awaited<ReturnType<typeof verifyAnswer>>;
    try {
      result = await verifyAnswer(baseURL, puzzle.id, {
        x: activeGesture.points[activeGesture.points.length - 1].x, trace: activeGesture.points,
      }, request.controller?.signal);
    } catch (error) {
      if (currentRequest.current === request) {
        setMessage(captchaErrorMessage(error, "暂时无法完成验证，请换一张再试"));
        setStatus("error");
      }
      return;
    }
    if (currentRequest.current !== request) return;
    if (Date.now() >= result.expiresAtMs) { reset(); return; }
    setExpiresAtMs(result.expiresAtMs);
    setStatus("passed");
    callbacks.current.onSuccess(result.token);
  }

  function cancelGesture() {
    if (gestureRef.current) { gestureRef.current = null; setPieceOffsetX(0); setStatus("ready"); }
  }

  const legacyMouse = useEffectEvent((event: MouseEvent) => {
    if (event.type === "mousedown") {
      if (event.button === 0) beginGesture("mouse", event.clientX, event.clientY);
    } else if (event.type === "mousemove") {
      if (gestureRef.current?.pointerId !== "mouse") return;
      if (typeof event.buttons === "number" && (event.buttons & 1) === 0) cancelGesture();
      else updatePointer("mouse", event);
    } else if (event.button === 0) finishPointer("mouse", event);
  });
  const legacyTouch = useEffectEvent((event: TouchEvent) => {
    for (let i = 0; i < event.changedTouches.length; i++) {
      const touch = event.changedTouches[i];
      if (event.type === "touchstart") {
        if (event.touches.length === 1 && beginGesture(touch.identifier, touch.clientX, touch.clientY)) {
          event.preventDefault(); // Suppress scrolling and the synthetic mouse gesture.
        }
      } else if (touch.identifier === gestureRef.current?.pointerId) {
        if (event.type === "touchcancel") cancelGesture();
        else if (event.type === "touchend") finishPointer(touch.identifier, touch);
        else updatePointer(touch.identifier, touch);
      }
    }
  });
  useLayoutEffect(() => {
    const thumb = thumbRef.current;
    const view = thumb?.ownerDocument.defaultView;
    if (!thumb || !view) return;
    pointerCapture.current = typeof view.PointerEvent === "function" && typeof thumb.setPointerCapture === "function";
    if (pointerCapture.current) return;
    thumb.addEventListener("mousedown", legacyMouse);
    view.addEventListener("mousemove", legacyMouse, true);
    view.addEventListener("mouseup", legacyMouse, true);
    view.addEventListener("blur", cancelGesture);
    const touchEvents = ["touchstart", "touchmove", "touchend", "touchcancel"] as const;
    for (const type of touchEvents) thumb.addEventListener(type, legacyTouch);
    return () => {
      thumb.removeEventListener("mousedown", legacyMouse);
      view.removeEventListener("mousemove", legacyMouse, true);
      view.removeEventListener("mouseup", legacyMouse, true);
      view.removeEventListener("blur", cancelGesture);
      for (const type of touchEvents) thumb.removeEventListener(type, legacyTouch);
    };
  }, []);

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
    if (!gestureRef.current) beginGesture(null, 0, 0);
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
    <div className="sieve-scene" style={{ paddingBottom: (puzzle ? puzzle.height / puzzle.width : 172 / 320) * 100 + "%" }}>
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
      <button type="button" ref={thumbRef} className="sieve-thumb" role="slider" aria-label="拼块位置"
        aria-description="用左右方向键移动拼块，按住 Shift 可加大步幅。按回车键验证，按 Esc 回到起点。"
        aria-valuemin={0} aria-valuemax={maxX} aria-valuenow={Math.round(pieceOffsetX)}
        disabled={status !== "ready" && status !== "active"}
        style={{ left: "calc(" + progress * 100 + "% - " + progress * 44 + "px)" }}
        onPointerDown={e => {
          if (pointerCapture.current && e.isPrimary && e.button === 0 && beginGesture(e.pointerId, e.clientX, e.clientY)) {
            e.currentTarget.setPointerCapture(e.pointerId);
          }
        }}
        onPointerMove={e => { if (pointerCapture.current) updatePointer(e.pointerId, e); }}
        onPointerUp={e => { if (pointerCapture.current) finishPointer(e.pointerId, e); }}
        onLostPointerCapture={cancelPointer} onPointerCancel={cancelPointer}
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

