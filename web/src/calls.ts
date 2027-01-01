import { callText, type CallLocale, type CallTextKey } from "./call-i18n";
import "./calls.css";

export type { CallLocale };

type Mode = "audio" | "video";
type Role = "caller" | "callee";
type Phase = "preparing" | "outgoing" | "incoming" | "connecting" | "active";
type Peer = { id: string; name: string };
type Selected = { id: string; name: string; online: boolean };
type SignalKind = "invite" | "accept" | "decline" | "busy" | "end" | "timeout" | "offer" | "answer" | "ice";
type SimpleKind = "accept" | "decline" | "busy" | "end" | "timeout";

type Signal =
  | { kind: "invite"; mode: Mode }
  | { kind: SimpleKind }
  | { kind: "offer" | "answer"; sdp: string }
  | { kind: "ice"; candidate: RTCIceCandidateInit };

type Incoming = { from: string; name: string; pair: string; signal: Signal };

type Session = {
  pair: string;
  peer: Peer;
  mode: Mode;
  role: Role;
  phase: Phase;
  since: number;
  announced: boolean;
  connectedAt?: number;
  stream?: MediaStream;
  pc?: RTCPeerConnection;
  audioStream: MediaStream;
  videoStream: MediaStream;
  pendingIce: RTCIceCandidateInit[];
  remoteReady: boolean;
  iceRestarts: number;
  muted: boolean;
  cameraOff: boolean;
  minimized: boolean;
  reconnecting: boolean;
  audioBlocked: boolean;
  chain: Promise<void>;
};

const SVG_NS = "http://www.w3.org/2000/svg";

function icon(paths: string[], size = 24): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.9");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("width", String(size));
  svg.setAttribute("height", String(size));
  for (const d of paths) {
    const p = document.createElementNS(SVG_NS, "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}

const PATHS = {
  phone: ["M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.5 19.5 0 0 1-6-6 19.79 19.79 0 0 1-3.07-8.67A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72c.127.96.361 1.903.7 2.81a2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45c.907.339 1.85.573 2.81.7A2 2 0 0 1 22 16.92z"],
  phoneDown: ["M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-3.33-2.67m-2.67-3.34a19.79 19.79 0 0 1-3.07-8.63A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91", "M23 1 1 23"],
  mic: ["M12 1a3 3 0 0 0-3 3v8a3 3 0 0 0 6 0V4a3 3 0 0 0-3-3z", "M19 10v2a7 7 0 0 1-14 0v-2", "M12 19v4", "M8 23h8"],
  micOff: ["M2 2l20 20", "M18.89 13.23A7.12 7.12 0 0 0 19 12v-2", "M5 10v2a7 7 0 0 0 12 5.32", "M15 9.34V4a3 3 0 0 0-5.94-.6", "M9 9v3a3 3 0 0 0 5.12 2.12", "M12 19v4", "M8 23h8"],
  video: ["M23 7l-7 5 7 5V7z", "M14 5H3a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2z"],
  videoOff: ["M2 2l20 20", "M16 16v1a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2m5.66 0H14a2 2 0 0 1 2 2v3.34l1 1L23 7v10"],
  min: ["M8 3v3a2 2 0 0 1-2 2H3", "M21 8h-3a2 2 0 0 1-2-2V3", "M3 16h3a2 2 0 0 1 2 2v3", "M16 21v-3a2 2 0 0 1 2-2h3"],
  exp: ["M8 3H5a2 2 0 0 0-2 2v3", "M21 8V5a2 2 0 0 0-2-2h-3", "M3 16v3a2 2 0 0 0 2 2h3", "M16 21h3a2 2 0 0 0 2-2v-3"],
  check: ["M20 6 9 17l-5-5"],
  x: ["M18 6 6 18", "M6 6l12 12"],
};

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text?: string): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

function makeBtn(cls: string, action: () => void): HTMLButtonElement {
  const b = el("button", cls);
  b.type = "button";
  b.addEventListener("click", action);
  return b;
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null;
}

function parseIncoming(msg: unknown): Incoming | undefined {
  if (!isRecord(msg) || msg.type !== "call") return undefined;
  if (typeof msg.from !== "string" || !msg.from || msg.from.length > 256) return undefined;
  if (typeof msg.pair !== "string" || !msg.pair || msg.pair.length > 128) return undefined;
  if (!isRecord(msg.data) || typeof msg.data.kind !== "string") return undefined;
  const d = msg.data;
  const name = typeof msg.name === "string" && msg.name.trim() ? msg.name : msg.from;
  let signal: Signal | undefined;
  switch (d.kind) {
    case "invite":
      if (d.mode !== "audio" && d.mode !== "video") return undefined;
      signal = { kind: "invite", mode: d.mode };
      break;
    case "accept":
    case "decline":
    case "busy":
    case "end":
    case "timeout":
      signal = { kind: d.kind };
      break;
    case "offer":
    case "answer":
      if (typeof d.sdp !== "string" || !d.sdp.startsWith("v=0") || d.sdp.length > 131072) return undefined;
      signal = { kind: d.kind, sdp: d.sdp };
      break;
    case "ice":
      if (!isRecord(d.candidate) || typeof d.candidate.candidate !== "string" || d.candidate.candidate.length > 8192) return undefined;
      signal = { kind: "ice", candidate: d.candidate as RTCIceCandidateInit };
      break;
    default:
      return undefined;
  }
  return { from: msg.from, name, pair: msg.pair, signal };
}

export function makePair(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function pad2(n: number): string {
  return n < 10 ? "0" + n : String(n);
}

function formatDuration(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return h > 0 ? `${h}:${pad2(m)}:${pad2(s)}` : `${pad2(m)}:${pad2(s)}`;
}

function stopTracks(stream?: MediaStream): void {
  if (!stream) return;
  for (const t of stream.getTracks()) {
    try { t.stop(); } catch { /* already ended */ }
  }
}

export function mediaErrorKey(err: unknown, mode: Mode, secure: boolean): CallTextKey {
  const name = isRecord(err) && typeof err.name === "string" ? err.name : "";
  if (!secure) return "insecure";
  if (name === "NotAllowedError" || name === "PermissionDeniedError" || name === "SecurityError") {
    return mode === "audio" ? "micDenied" : "camDenied";
  }
  if (name === "NotFoundError" || name === "DevicesNotFoundError") {
    return mode === "video" ? "camMissing" : "micMissing";
  }
  if (name === "NotReadableError" || name === "TrackStartError" || name === "OverconstrainedError") {
    return "deviceBusy";
  }
  return "mediaFailed";
}

export class Calls {
  readonly controls: HTMLElement;
  get busy(){return Boolean(this.call);}

  private locale: CallLocale;
  private send: (data: object) => boolean;
  private iceServers: RTCIceServer[];
  private selected?: Selected;
  private connected = false;
  private destroyed = false;
  private call?: Session;

  private root: HTMLElement;
  private audioWrap: HTMLSpanElement;
  private videoWrap: HTMLSpanElement;
  private audioBtn: HTMLButtonElement;
  private videoBtn: HTMLButtonElement;
  private audioLabel: HTMLSpanElement;
  private videoLabel: HTMLSpanElement;
  private activePill: HTMLButtonElement;
  private activePillText: HTMLSpanElement;

  private incomingEl: HTMLElement;
  private inAvatar: HTMLElement;
  private inName: HTMLElement;
  private inSub: HTMLElement;
  private inAccept: HTMLButtonElement;
  private inDecline: HTMLButtonElement;
  private inAcceptLabel: HTMLSpanElement;
  private inDeclineLabel: HTMLSpanElement;

  private panelEl: HTMLElement;
  private peerNameEl: HTMLElement;
  private timeEl: HTMLElement;
  private minBtn: HTMLButtonElement;
  private stageAvatarEl: HTMLElement;
  private stageAvatarCircle: HTMLElement;
  private stageAvatarHint: HTMLElement;
  private localWrap: HTMLElement;
  private localOffEl: HTMLElement;
  private remoteVideo: HTMLVideoElement;
  private localVideo: HTMLVideoElement;
  private remoteAudio: HTMLAudioElement;
  private statusEl: HTMLElement;
  private badgesEl: HTMLElement;
  private soundBtn: HTMLButtonElement;
  private muteBtn: HTMLButtonElement;
  private muteCircle: HTMLElement;
  private muteLabel: HTMLElement;
  private camBtn: HTMLButtonElement;
  private camCircle: HTMLElement;
  private camLabel: HTMLElement;
  private endBtn: HTMLButtonElement;
  private endLabel: HTMLElement;

  private toastsEl: HTMLElement;
  private toastTimers = new Set<number>();
  private tickTimer?: number;
  private reconnectTimer?: number;
  private restartTimer?: number;
  private ringTimer?: number;
  private audioCtx?: AudioContext;

  constructor(locale: CallLocale, send: (data: object) => boolean, iceServers: RTCIceServer[], private readonly inConference:()=>boolean, chatButton:HTMLButtonElement) {
    this.locale = locale;
    this.send = send;
    this.iceServers = Array.isArray(iceServers) ? iceServers : [];

    this.controls = el("div", "qd-call-controls");
    this.controls.setAttribute("role", "group");
    this.audioBtn = this.makeHeaderButton("audio", () => this.startOutgoing("audio"));
    this.videoBtn = this.makeHeaderButton("video", () => this.startOutgoing("video"));
    this.audioWrap = this.audioBtn.parentElement as HTMLSpanElement;
    this.videoWrap = this.videoBtn.parentElement as HTMLSpanElement;
    this.audioLabel = this.audioBtn.querySelector("span") as HTMLSpanElement;
    this.videoLabel = this.videoBtn.querySelector("span") as HTMLSpanElement;

    this.activePill = makeBtn("qd-call-active-pill", () => this.setMinimized(false));
    const dot = el("span", "qd-call-dot");
    dot.setAttribute("aria-hidden", "true");
    this.activePillText = el("span");
    this.activePill.append(dot, this.activePillText);
    this.activePill.hidden = true;
    this.controls.append(this.audioWrap, this.videoWrap, this.activePill);

    this.root = el("div", "qd-call-root");

    this.incomingEl = el("section", "qd-call-incoming");
    this.incomingEl.setAttribute("role", "alertdialog");
    this.incomingEl.setAttribute("aria-live", "assertive");
    const inMain = el("div", "qd-call-in-main");
    this.inAvatar = el("div", "qd-call-avatar");
    const inText = el("div", "qd-call-in-text");
    this.inName = el("strong", "qd-call-in-name");
    this.inSub = el("div", "qd-call-in-sub");
    inText.append(this.inName, this.inSub);
    inMain.append(this.inAvatar, inText);
    const inActions = el("div", "qd-call-in-actions");
    this.inDecline = makeBtn("qd-call-answer qd-call-answer-decline", () => this.userHangup());
    this.inDeclineLabel = el("span");
    this.inDecline.replaceChildren(this.inDeclineLabel);
    const declineIcon = icon(PATHS.phoneDown);
    this.inDecline.prepend(declineIcon);
    this.inAccept = makeBtn("qd-call-answer qd-call-answer-accept", () => this.acceptIncoming());
    this.inAcceptLabel = el("span");
    this.inAccept.append(icon(PATHS.check), this.inAcceptLabel);
    inActions.append(this.inDecline, this.inAccept);
    this.incomingEl.append(inMain, inActions);
    this.incomingEl.hidden = true;

    this.panelEl = el("section", "qd-call-panel");
    this.panelEl.setAttribute("role", "dialog");
    const head = el("div", "qd-call-head");
    const peerBox = el("div", "qd-call-peer");
    this.peerNameEl = el("strong", "qd-call-peer-name");
    this.timeEl = el("span", "qd-call-time");
    peerBox.append(this.peerNameEl);
    const headRight = el("div", "qd-call-head-right");
    this.minBtn = makeBtn("qd-call-icon-btn", () => {
      if (this.call) this.setMinimized(!this.call.minimized);
    });
    headRight.append(this.timeEl, chatButton, this.minBtn);
    head.append(peerBox, headRight);

    this.stageAvatarEl = el("div", "qd-call-stage-avatar");
    this.stageAvatarCircle = el("div", "qd-call-stage-avatar-circle");
    this.stageAvatarHint = el("small");
    this.stageAvatarEl.append(this.stageAvatarCircle, this.stageAvatarHint);

    this.remoteVideo = el("video", "qd-call-remote");
    this.remoteVideo.autoplay = true;
    this.remoteVideo.playsInline = true;
    this.remoteVideo.muted = true;
    this.remoteVideo.setAttribute("playsinline", "");

    this.localWrap = el("div", "qd-call-local-wrap");
    this.localVideo = el("video", "qd-call-local");
    this.localVideo.autoplay = true;
    this.localVideo.playsInline = true;
    this.localVideo.muted = true;
    this.localVideo.setAttribute("playsinline", "");
    this.localOffEl = el("div", "qd-call-local-off");
    this.localWrap.append(this.localVideo, this.localOffEl);

    const stage = el("div", "qd-call-stage");
    stage.append(this.remoteVideo, this.stageAvatarEl, this.localWrap);

    this.remoteAudio = el("audio");
    this.remoteAudio.autoplay = true;
    this.remoteAudio.hidden = true;

    const statusRow = el("div", "qd-call-status-row");
    this.statusEl = el("span", "qd-call-status");
    this.statusEl.setAttribute("role", "status");
    this.badgesEl = el("div", "qd-call-badges");
    statusRow.append(this.statusEl, this.badgesEl);
    this.soundBtn = makeBtn("qd-call-sound-btn", () => this.resumeSound());
    this.soundBtn.hidden = true;

    const actions = el("div", "qd-call-actions");
    this.muteBtn = makeBtn("qd-call-action qd-call-action-mute", () => this.toggleMute());
    this.muteCircle = el("span", "qd-call-action-circle");
    this.muteLabel = el("small");
    this.muteBtn.append(this.muteCircle, this.muteLabel);

    this.camBtn = makeBtn("qd-call-action qd-call-action-cam", () => this.toggleCamera());
    this.camCircle = el("span", "qd-call-action-circle");
    this.camLabel = el("small");
    this.camBtn.append(this.camCircle, this.camLabel);

    this.endBtn = makeBtn("qd-call-action qd-call-action-end", () => this.userHangup());
    const endCircle = el("span", "qd-call-action-circle");
    endCircle.append(icon(PATHS.phoneDown));
    this.endLabel = el("small");
    this.endBtn.append(endCircle, this.endLabel);

    actions.append(this.muteBtn, this.camBtn, this.endBtn);
    this.panelEl.append(head, stage, statusRow, this.soundBtn, actions, this.remoteAudio);
    this.panelEl.hidden = true;

    this.toastsEl = el("div", "qd-call-toasts");
    this.toastsEl.setAttribute("aria-live", "polite");
    this.toastsEl.setAttribute("role", "status");

    this.root.append(this.incomingEl, this.panelEl, this.toastsEl);
    document.body.append(this.root);
    window.addEventListener("pagehide", this.onPageHide);

    this.refreshControls();
  }

  private onPageHide = (): void => {
    if (this.call) this.finish(this.call, undefined, "info", "end");
  };

  update(selected: { id: string; name: string; online: boolean } | undefined, connected: boolean): void {
    if (this.destroyed) return;
    this.selected = selected && typeof selected.id === "string" && selected.id
      ? { id: selected.id, name: typeof selected.name === "string" && selected.name ? selected.name : selected.id, online: Boolean(selected.online) }
      : undefined;
    this.connected = Boolean(connected);
    this.refreshControls();
  }

  receive(msg: unknown): void {
    if (this.destroyed) return;
    const parsed = parseIncoming(msg);
    if (!parsed) return;
    const { from, name, pair, signal } = parsed;

    if (signal.kind === "invite") {
      if (this.call) {
        const current = this.call;
        if (current.phase === "incoming" && current.pair === pair && current.peer.id === from) return;
        this.rawSend(from, pair, { kind: "busy" });
        return;
      }
      if (this.inConference() || !this.canUseMedia()) {
        this.rawSend(from, pair, { kind: "busy" });
        return;
      }
      const session: Session = {
        pair,
        peer: { id: from, name },
        mode: signal.mode,
        role: "callee",
        phase: "incoming",
        since: Date.now(),
        announced: true,
        audioStream: new MediaStream(),
        videoStream: new MediaStream(),
        pendingIce: [],
        remoteReady: false,
        iceRestarts: 0,
        muted: false,
        cameraOff: false,
        minimized: false,
        reconnecting: false,
        audioBlocked: false,
        chain: Promise.resolve(),
      };
      this.call = session;
      this.startTick();
      this.startRing();
      this.render();
      try { navigator.vibrate?.([160, 80, 160]); } catch { /* vibration optional */ }
      return;
    }

    const s = this.call;
    if (!s || s.pair !== pair || from !== s.peer.id) return;

    switch (signal.kind) {
      case "accept":
        if (s.role !== "caller" || s.phase !== "outgoing") return;
        s.phase = "connecting";
        s.since = Date.now();
        this.stopRing();
        this.render();
        try {
          if (!s.pc) this.setupPc(s);
        } catch {
          this.finish(s, "signalFailed", "error", "end");
          return;
        }
        this.sendOffer(s, false);
        return;

      case "offer":
        if (s.role !== "callee" || !s.pc) return;
        this.enqueue(s, async () => {
          const pc = s.pc;
          if (!pc || this.call !== s || s.pc !== pc || pc.signalingState !== "stable") return;
          await pc.setRemoteDescription({ type: "offer", sdp: signal.sdp });
          if (this.call !== s || s.pc !== pc) return;
          s.remoteReady = true;
          await this.flushIce(s);
          if (this.call !== s || s.pc !== pc) return;
          const answer = await pc.createAnswer();
          if (this.call !== s || s.pc !== pc) return;
          await pc.setLocalDescription(answer);
          if (this.call !== s || s.pc !== pc) return;
          const sdp = pc.localDescription?.sdp || answer.sdp || "";
          if (!sdp || !this.sendFor(s, { kind: "answer", sdp })) {
            this.finish(s, "sendFailed", "error", "end");
          }
        });
        return;

      case "answer":
        if (s.role !== "caller" || !s.pc) return;
        this.enqueue(s, async () => {
          const pc = s.pc;
          if (!pc || this.call !== s || s.pc !== pc || pc.signalingState !== "have-local-offer") return;
          await pc.setRemoteDescription({ type: "answer", sdp: signal.sdp });
          if (this.call !== s || s.pc !== pc) return;
          s.remoteReady = true;
          await this.flushIce(s);
        });
        return;

      case "ice":
        this.enqueue(s, async () => {
          const pc = s.pc;
          if (!pc || this.call !== s || s.pc !== pc) return;
          if (s.remoteReady || pc.remoteDescription) {
            await pc.addIceCandidate(signal.candidate).catch(() => undefined);
          } else if (s.pendingIce.length < 256) {
            s.pendingIce.push(signal.candidate);
          }
        });
        return;

      case "decline":
        this.finish(s, s.role === "caller" ? "declined" : "ended");
        return;
      case "busy":
        this.finish(s, "busy");
        return;
      case "end":
        this.finish(s, "ended");
        return;
      case "timeout":
        this.finish(s, s.role === "caller" ? "timeoutOut" : "timeoutIn");
        return;
    }
  }

  disconnect(): void {
    if (this.destroyed) return;
    this.connected = false;
    if (this.call) this.finish(this.call, "connectionLost", "info", "end");
    else this.refreshControls();
  }

  destroy(): void {
    if (this.destroyed) return;
    this.destroyed = true;
    if (this.call) this.finish(this.call, undefined);
    this.stopRing();
    if (this.tickTimer !== undefined) window.clearInterval(this.tickTimer);
    this.tickTimer = undefined;
    this.clearReconnectTimer();
    for (const id of this.toastTimers) window.clearTimeout(id);
    this.toastTimers.clear();
    window.removeEventListener("pagehide", this.onPageHide);
    if (this.audioCtx) {
      void this.audioCtx.close().catch(() => undefined);
      this.audioCtx = undefined;
    }
    this.controls.remove();
    this.root.remove();
  }

  private canUseMedia(): boolean {
    if (typeof window === "undefined" || typeof RTCPeerConnection === "undefined") return false;
    return Boolean(navigator.mediaDevices && typeof navigator.mediaDevices.getUserMedia === "function");
  }

  private makeHeaderButton(mode: Mode, action: () => void): HTMLButtonElement {
    const wrap = el("span", "qd-call-btn-wrap");
    const b = makeBtn("qd-call-btn", action);
    b.append(icon(mode === "audio" ? PATHS.phone : PATHS.video), el("span"));
    wrap.append(b);
    this.controls.append(wrap);
    return b;
  }

  private startBlockKey(): CallTextKey | undefined {
    if (this.inConference()) return "busy";
    if (!this.canUseMedia()) return this.canUseRtcOnly() ? "insecure" : "unsupported";
    if (!this.selected) return "choosePeer";
    if (!this.selected.online) return "peerOffline";
    if (!this.connected) return "notConnected";
    return undefined;
  }

  private canUseRtcOnly(): boolean {
    return typeof RTCPeerConnection !== "undefined";
  }

  private startOutgoing(mode: Mode): void {
    if (this.destroyed || this.call) return;
    const blocked = this.startBlockKey();
    if (blocked) {
      this.showToast(callText(this.locale, blocked), "info");
      return;
    }
    const sel = this.selected!;
    const s: Session = {
      pair: makePair(),
      peer: { id: sel.id, name: sel.name },
      mode,
      role: "caller",
      phase: "preparing",
      since: Date.now(),
      announced: false,
      audioStream: new MediaStream(),
      videoStream: new MediaStream(),
      pendingIce: [],
      remoteReady: false,
      iceRestarts: 0,
      muted: false,
      cameraOff: false,
      minimized: false,
      reconnecting: false,
      audioBlocked: false,
      chain: Promise.resolve(),
    };
    this.call = s;
    this.startTick();
    this.render();
    this.captureMedia(mode).then((stream) => {
      if (this.call !== s || this.destroyed) {
        stopTracks(stream);
        return;
      }
      try {
        s.stream = stream;
        this.wireLocalTracks(s);
        this.setupPc(s);
      } catch {
        stopTracks(stream);
        this.finish(s, "signalFailed", "error", "end");
        return;
      }
      const ok = this.sendFor(s, { kind: "invite", mode });
      if (this.call !== s) return;
      if (!ok) {
        this.finish(s, "sendFailed", "error");
        return;
      }
      s.announced = true;
      s.phase = "outgoing";
      s.since = Date.now();
      this.render();
    }).catch((err: unknown) => {
      if (this.call !== s) return;
      this.finish(s, mediaErrorKey(err, mode, window.isSecureContext), "error", s.announced ? "end" : undefined);
    });
  }

  private acceptIncoming(): void {
    const s = this.call;
    if (!s || s.phase !== "incoming" || s.role !== "callee") return;
    if (!this.canUseMedia()) {
      this.finish(s, this.canUseRtcOnly() ? "insecure" : "unsupported", "error", "decline");
      return;
    }
    this.stopRing();
    s.phase = "connecting";
    s.since = Date.now();
    this.render();
    this.captureMedia(s.mode).then((stream) => {
      if (this.call !== s || this.destroyed) {
        stopTracks(stream);
        return;
      }
      try {
        s.stream = stream;
        this.wireLocalTracks(s);
        this.setupPc(s);
      } catch {
        this.finish(s, "signalFailed", "error", "decline");
        return;
      }
      if (!this.sendFor(s, { kind: "accept" })) {
        this.finish(s, "sendFailed", "error", "decline");
        return;
      }
      s.announced = true;
      this.render();
    }).catch((err: unknown) => {
      if (this.call !== s) return;
      this.finish(s, mediaErrorKey(err, s.mode, window.isSecureContext), "error", "decline");
    });
  }

  private captureMedia(mode: Mode): Promise<MediaStream> {
    const audio: MediaTrackConstraints = { echoCancellation: true, noiseSuppression: true, autoGainControl: true };
    if (mode === "audio") return navigator.mediaDevices.getUserMedia({ audio, video: false });
    return navigator.mediaDevices.getUserMedia({
      audio,
      video: { width: { ideal: 1280 }, height: { ideal: 720 }, facingMode: "user" },
    }).catch((err: unknown) => {
      const name = isRecord(err) && typeof err.name === "string" ? err.name : "";
      if (name === "OverconstrainedError") return navigator.mediaDevices.getUserMedia({ audio, video: true });
      throw err;
    });
  }

  private wireLocalTracks(s: Session): void {
    const stream = s.stream;
    if (!stream) return;
    for (const track of stream.getTracks()) {
      track.addEventListener("ended", () => {
        if (this.call !== s || this.destroyed) return;
        if (track.kind === "audio") {
          this.finish(s, "deviceLost", "error", "end");
        } else {
          s.cameraOff = true;
          this.render();
        }
      });
    }
    this.localVideo.srcObject = stream;
    void this.localVideo.play().catch(() => undefined);
  }

  private setupPc(s: Session): void {
    const stream = s.stream;
    if (!stream) throw new Error("no local stream");
    const pc = new RTCPeerConnection({ iceServers: this.iceServers, iceTransportPolicy: "all" });
    s.pc = pc;
    for (const track of stream.getTracks()) pc.addTrack(track, stream);
    pc.onicecandidate = (event) => {
      if (this.call !== s || s.pc !== pc || this.destroyed) return;
      if (event.candidate) this.sendFor(s, { kind: "ice", candidate: event.candidate.toJSON() });
    };
    pc.ontrack = (event) => {
      if (this.call !== s || s.pc !== pc || this.destroyed) return;
      const track = event.track;
      const target = track.kind === "audio" ? s.audioStream : s.videoStream;
      if (!target.getTracks().includes(track)) target.addTrack(track);
      if (track.kind === "video") {
        const onChange = () => { if (this.call === s) this.render(); };
        track.addEventListener("mute", onChange);
        track.addEventListener("unmute", onChange);
        track.addEventListener("ended", onChange);
      }
      this.bindRemoteStreams(s);
      if (pc.connectionState === "connected" || pc.iceConnectionState === "connected" || pc.iceConnectionState === "completed") {
        this.markConnected(s);
      } else {
        this.render();
      }
    };
    pc.onconnectionstatechange = () => this.onPcState(s);
    pc.oniceconnectionstatechange = () => this.onPcState(s);
  }

  private bindRemoteStreams(s: Session): void {
    if (this.remoteVideo.srcObject !== s.videoStream) this.remoteVideo.srcObject = s.videoStream;
    if (this.remoteAudio.srcObject !== s.audioStream) this.remoteAudio.srcObject = s.audioStream;
    if (s.videoStream.getVideoTracks().length) void this.remoteVideo.play().catch(() => undefined);
    if (s.audioStream.getAudioTracks().length && this.remoteAudio.paused) {
      void this.remoteAudio.play().then(() => {
        if (this.call === s && s.audioBlocked) {
          s.audioBlocked = false;
          this.render();
        }
      }).catch(() => {
        if (this.call === s && !s.audioBlocked) {
          s.audioBlocked = true;
          this.render();
        }
      });
    }
  }

  private resumeSound(): void {
    const s = this.call;
    if (!s) return;
    this.remoteAudio.muted = false;
    void this.remoteAudio.play().then(() => {
      if (this.call === s) {
        s.audioBlocked = false;
        this.render();
      }
    }).catch(() => undefined);
  }

  private onPcState(s: Session): void {
    const pc = s.pc;
    if (!pc || this.call !== s || this.destroyed) return;
    const cs = pc.connectionState;
    const ics = pc.iceConnectionState;
    if (cs === "closed") {
      this.finish(s, "ended", "info", "end");
      return;
    }
    if (cs === "connected" || ics === "connected" || ics === "completed") {
      this.markConnected(s);
      return;
    }
    if (s.phase === "connecting" || s.phase === "active") {
      if (cs === "failed" || ics === "failed" || cs === "disconnected" || ics === "disconnected") {
        s.reconnecting = true;
        this.renderStatusOnly();
        if (this.reconnectTimer === undefined) {
          const grace = cs === "failed" || ics === "failed" ? 20000 : 22000;
          this.reconnectTimer = window.setTimeout(() => {
            this.reconnectTimer = undefined;
            if (this.call !== s || this.destroyed) return;
            const curCs = s.pc?.connectionState;
            const curIcs = s.pc?.iceConnectionState;
            if (curCs === "connected" || curIcs === "connected" || curIcs === "completed") {
              this.markConnected(s);
            } else {
              this.finish(s, "callDropped", "error", "end");
            }
          }, grace);
          if (s.role === "caller" && s.pc?.remoteDescription && s.iceRestarts < 6) {
            this.restartTimer = window.setTimeout(() => {
              this.restartTimer = undefined;
              if (this.call !== s || this.destroyed || !s.pc) return;
              const cNow = s.pc.connectionState;
              const iNow = s.pc.iceConnectionState;
              if (cNow === "connected" || iNow === "connected" || iNow === "completed") {
                this.markConnected(s);
                return;
              }
              s.iceRestarts++;
              this.sendOffer(s, true);
            }, 3000);
          }
        }
      }
    }
  }

  private sendOffer(s: Session, iceRestart: boolean): void {
    if (s.role !== "caller") return;
    this.enqueue(s, async () => {
      const pc = s.pc;
      if (!pc || this.call !== s || s.pc !== pc || pc.signalingState !== "stable") return;
      const offer = await pc.createOffer(iceRestart ? { iceRestart: true } : undefined);
      if (this.call !== s || s.pc !== pc) return;
      await pc.setLocalDescription(offer);
      if (this.call !== s || s.pc !== pc) return;
      const sdp = pc.localDescription?.sdp || offer.sdp || "";
      if (!sdp || !this.sendFor(s, { kind: "offer", sdp })) {
        this.finish(s, "sendFailed", "error", "end");
      }
    });
  }

  private markConnected(s: Session): void {
    if (this.call !== s) return;
    const wasActive = s.phase === "active";
    if (s.phase === "connecting") {
      s.phase = "active";
      s.since = Date.now();
    }
    if (!s.connectedAt) s.connectedAt = Date.now();
    s.reconnecting = false;
    this.clearReconnectTimer();
    this.bindRemoteStreams(s);
    if (!wasActive) this.render();
    else this.renderStatusOnly();
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer !== undefined) {
      window.clearTimeout(this.reconnectTimer);
      this.reconnectTimer = undefined;
    }
    if (this.restartTimer !== undefined) {
      window.clearTimeout(this.restartTimer);
      this.restartTimer = undefined;
    }
  }

  private async flushIce(s: Session): Promise<void> {
    const pc = s.pc;
    if (!pc) return;
    const pending = s.pendingIce.splice(0);
    for (const c of pending) {
      if (this.call !== s || s.pc !== pc) return;
      await pc.addIceCandidate(c).catch(() => undefined);
    }
  }

  private enqueue(s: Session, task: () => Promise<void>): void {
    s.chain = s.chain.then(task).catch((err: unknown) => {
      if (this.call !== s || this.destroyed) return;
      const name = isRecord(err) && typeof err.name === "string" ? err.name : "";
      if (name === "InvalidStateError" && s.phase === "active") return;
      this.finish(s, "signalFailed", "error", "end");
    });
  }

  private sendFor(s: Session, data: Signal): boolean {
    if (this.call !== s || this.destroyed) return false;
    return this.rawSend(s.peer.id, s.pair, data);
  }

  private rawSend(to: string, pair: string, data: Signal): boolean {
    try {
      return this.send({ type: "call", to, pair, data }) !== false;
    } catch {
      return false;
    }
  }

  private toggleMute(): void {
    const s = this.call;
    if (!s) return;
    s.muted = !s.muted;
    for (const track of s.stream?.getAudioTracks() ?? []) track.enabled = !s.muted;
    this.render();
  }

  private toggleCamera(): void {
    const s = this.call;
    if (!s || s.mode !== "video") return;
    s.cameraOff = !s.cameraOff;
    for (const track of s.stream?.getVideoTracks() ?? []) {
      if (track.readyState === "live") track.enabled = !s.cameraOff;
    }
    this.render();
  }

  private setMinimized(value: boolean): void {
    const s = this.call;
    if (!s) return;
    s.minimized = value;
    this.render();
  }

  private userHangup(): void {
    const s = this.call;
    if (!s) return;
    if (s.phase === "incoming") {
      this.finish(s, undefined, "info", "decline");
    } else if (s.phase === "preparing" || s.phase === "outgoing") {
      this.finish(s, undefined, "info", s.announced ? "end" : undefined);
    } else {
      this.finish(s, undefined, "info", "end");
    }
  }

  private finish(s: Session, toastKey?: CallTextKey, tone: "info" | "error" = "info", notify?: SimpleKind): void {
    if (this.call !== s) return;
    if (notify) this.sendFor(s, { kind: notify });
    this.call = undefined;
    this.stopRing();
    this.clearReconnectTimer();
    if (this.tickTimer !== undefined) {
      window.clearInterval(this.tickTimer);
      this.tickTimer = undefined;
    }
    if (s.pc) {
      s.pc.onicecandidate = null;
      s.pc.ontrack = null;
      s.pc.onconnectionstatechange = null;
      s.pc.oniceconnectionstatechange = null;
      try { s.pc.close(); } catch { /* already closed */ }
      s.pc = undefined;
    }
    stopTracks(s.stream);
    stopTracks(s.audioStream);
    stopTracks(s.videoStream);
    s.stream = undefined;
    for (const media of [this.localVideo, this.remoteVideo, this.remoteAudio]) {
      try {
        media.pause();
        media.srcObject = null;
      } catch { /* element teardown safe */ }
    }

    this.render();
    if (toastKey) this.showToast(callText(this.locale, toastKey), tone);
  }

  private statusText(s: Session): string {
    const t = (k: CallTextKey) => callText(this.locale, k);
    if (s.reconnecting) return t("reconnecting");
    switch (s.phase) {
      case "preparing": return t("preparing");
      case "outgoing": return `${t("calling")} ${t("ringOutHint")}`;
      case "incoming": return s.mode === "video" ? t("incomingVideo") : t("incomingVoice");
      case "connecting": return t("connecting");
      case "active": return t("inCall");
    }
  }

  private startTick(): void {
    if (this.tickTimer !== undefined) window.clearInterval(this.tickTimer);
    this.tickTimer = window.setInterval(() => this.tick(), 500);
  }

  private tick(): void {
    const s = this.call;
    if (!s || this.destroyed) return;
    if (s.phase === "connecting" && Date.now()-s.since>45000) {
      this.finish(s, "signalFailed", "error", "end");
      return;
    }
    if ((s.phase === "outgoing" || s.phase === "incoming") && Date.now() - s.since >= 52_000) {
      this.finish(s, s.role === "caller" ? "timeoutOut" : "timeoutIn", "info", "timeout");
      return;
    }
    this.renderStatusOnly();
  }

  private renderStatusOnly(): void {
    const s = this.call;
    if (!s) {
      this.activePill.hidden = true;
      return;
    }
    const status = this.statusText(s);
    if (this.statusEl.textContent !== status) this.statusEl.textContent = status;
    const time = s.connectedAt ? formatDuration(Date.now() - s.connectedAt) : formatDuration(Date.now() - s.since);
    if (this.timeEl.textContent !== time) this.timeEl.textContent = time;
    if (!this.activePill.hidden) {
      const pill = `${s.phase === "incoming" || s.phase === "outgoing" ? callText(this.locale, "calling") : time}`;
      if (this.activePillText.textContent !== pill) this.activePillText.textContent = pill;
    }
    const hint = s.mode === "video" && s.phase === "active" ? callText(this.locale, "peerCamOff") : status;
    if (this.stageAvatarHint.textContent !== hint) this.stageAvatarHint.textContent = hint;
  }

  private refreshControls(): void {
    const blocked = this.startBlockKey();
    const busy = Boolean(this.call);
    const t = (k: CallTextKey) => callText(this.locale, k);
    this.audioLabel.textContent = t("audioCall");
    this.videoLabel.textContent = t("videoCall");
    this.audioBtn.disabled = busy || Boolean(blocked);
    this.videoBtn.disabled = busy || Boolean(blocked);
    this.audioBtn.title = busy ? "" : blocked ? t(blocked) : t("audioCall");
    this.videoBtn.title = busy ? "" : blocked ? t(blocked) : t("videoCall");
    this.audioBtn.setAttribute("aria-label", this.audioBtn.title || t("audioCall"));
    this.videoBtn.setAttribute("aria-label", this.videoBtn.title || t("videoCall"));
    this.audioWrap.title = busy ? t("inCall") : blocked ? t(blocked) : t("audioCall");
    this.videoWrap.title = busy ? t("inCall") : blocked ? t(blocked) : t("videoCall");
    this.activePill.hidden = !this.call;
  }

  private render(): void {
    this.refreshControls();
    const s = this.call;
    const t = (k: CallTextKey) => callText(this.locale, k);
    const showIncoming = Boolean(s && s.phase === "incoming");
    this.incomingEl.hidden = !showIncoming;
    this.panelEl.hidden = !s || showIncoming;
    this.soundBtn.hidden = !(s && !showIncoming && s.audioBlocked);

    if (s && s.phase === "incoming") {
      this.inName.textContent = s.peer.name;
      this.inSub.textContent = s.mode === "video" ? t("incomingVideo") : t("incomingVoice");
      this.incomingEl.setAttribute("aria-label", `${s.peer.name} - ${this.inSub.textContent}`);
      this.inAvatar.replaceChildren(icon(s.mode === "video" ? PATHS.video : PATHS.phone, 25));
      this.inAcceptLabel.textContent = t("accept");
      this.inDeclineLabel.textContent = t("decline");
      this.inAccept.disabled = false;
      this.inDecline.disabled = false;
    }

    if (s && !showIncoming) {
      this.panelEl.classList.toggle("qd-call-audio-only", s.mode === "audio");
      this.panelEl.classList.toggle("qd-call-min", s.minimized);
      this.panelEl.setAttribute("aria-label", `${t(s.mode === "video" ? "videoCall" : "audioCall")} - ${s.peer.name}`);
      this.peerNameEl.textContent = s.peer.name;
      this.minBtn.replaceChildren(icon(s.minimized ? PATHS.exp : PATHS.min));
      this.minBtn.setAttribute("aria-label", t(s.minimized ? "expand" : "minimize"));
      this.minBtn.title = t(s.minimized ? "expand" : "minimize");

      this.stageAvatarCircle.textContent = Array.from(s.peer.name.trim())[0]?.toUpperCase() || "?";
      const remoteVideoLive = s.videoStream.getVideoTracks().some((track) => track.readyState === "live" && !track.muted);
      this.stageAvatarEl.hidden = s.mode === "video" && s.phase === "active" && remoteVideoLive;
      this.localOffEl.textContent = t("camOff");
      this.localOffEl.hidden = !s.cameraOff;
      this.localWrap.classList.toggle("qd-call-no-cam", s.cameraOff);

      this.muteCircle.replaceChildren(icon(s.muted ? PATHS.micOff : PATHS.mic));
      this.muteBtn.setAttribute("aria-pressed", String(s.muted));
      this.muteLabel.textContent = t(s.muted ? "unmute" : "mute");
      this.muteBtn.setAttribute("aria-label", this.muteLabel.textContent);
      this.muteBtn.title = this.muteLabel.textContent;

      this.camBtn.hidden = s.mode !== "video";
      this.camCircle.replaceChildren(icon(s.cameraOff ? PATHS.videoOff : PATHS.video));
      this.camBtn.setAttribute("aria-pressed", String(s.cameraOff));
      this.camLabel.textContent = t(s.cameraOff ? "cameraOn" : "cameraOff");
      this.camBtn.setAttribute("aria-label", this.camLabel.textContent);
      this.camBtn.title = this.camLabel.textContent;

      this.soundBtn.textContent = t("tapForSound");
      this.soundBtn.title = t("tapForSound");
      this.endLabel.textContent = t(s.phase === "preparing" || s.phase === "outgoing" ? "cancel" : "hangup");
      this.endBtn.setAttribute("aria-label", this.endLabel.textContent);
      this.endBtn.title = this.endLabel.textContent;

      const badges: HTMLElement[] = [];
      if (s.muted) badges.push(el("span", "qd-call-badge", t("micMuted")));
      if (s.mode === "video" && s.cameraOff) badges.push(el("span", "qd-call-badge", t("camOff")));
      this.badgesEl.replaceChildren(...badges);
    }
    this.renderStatusOnly();
  }

  private showToast(text: string, tone: "info" | "error"): void {
    if (this.destroyed) return;
    const item = el("div", "qd-call-toast");
    item.dataset.tone = tone;
    item.dataset.qdCallToast = "1";
    const msg = el("span", "", text);
    const close = makeBtn("", () => {
      item.remove();
    });
    close.textContent = "×";
    close.setAttribute("aria-label", callText(this.locale, "close"));
    item.append(msg, close);
    this.toastsEl.append(item);
    while (this.toastsEl.children.length > 3) this.toastsEl.firstElementChild?.remove();
    const timer = window.setTimeout(() => {
      this.toastTimers.delete(timer);
      item.remove();
    }, tone === "error" ? 6500 : 4500);
    this.toastTimers.add(timer);
  }

  private startRing(): void {
    this.stopRing();
    this.playChime();
    this.ringTimer = window.setInterval(() => this.playChime(), 2300);
  }

  private stopRing(): void {
    if (this.ringTimer !== undefined) {
      window.clearInterval(this.ringTimer);
      this.ringTimer = undefined;
    }
    try { navigator.vibrate?.(0); } catch { /* optional */ }
  }

  private playChime(): void {
    try {
      const Ctor = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (!Ctor) return;
      if (!this.audioCtx) this.audioCtx = new Ctor();
      const ctx = this.audioCtx;
      if (ctx.state === "suspended") void ctx.resume().catch(() => undefined);
      const base = ctx.currentTime;
      for (const [freq, offset, dur] of [[880, 0, 0.32], [659, 0.38, 0.42]] as const) {
        const osc = ctx.createOscillator();
        const gain = ctx.createGain();
        const t0 = base + offset;
        osc.type = "sine";
        osc.frequency.setValueAtTime(freq, t0);
        gain.gain.setValueAtTime(0.0001, t0);
        gain.gain.exponentialRampToValueAtTime(0.07, t0 + 0.04);
        gain.gain.exponentialRampToValueAtTime(0.0001, t0 + dur);
        osc.connect(gain);
        gain.connect(ctx.destination);
        osc.onended = () => {
          try { osc.disconnect(); gain.disconnect(); } catch { /* cleaned */ }
        };
        osc.start(t0);
        osc.stop(t0 + dur + 0.03);
      }
    } catch { /* audio cue is best-effort */ }
  }
}
