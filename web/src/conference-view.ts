import { conferenceText, type ConferenceLocale, type ConferenceTextKey } from "./conference-i18n";
import "./conference.css";

export type { ConferenceLocale };

export type ConferenceAction = "join" | "dismiss" | "leave" | "mic" | "camera" | "minimize" | "expand" | "fullscreen";

export type ConferencePerson = {
  id: string;
  name: string;
  self: boolean;
  stream?: MediaStream;
  muted: boolean;
  cameraOff: boolean;
  connected: boolean;
};

export type ConferenceModel = {
  phase: "idle" | "invited" | "available" | "preparing" | "active" | "minimized";
  mode: "audio" | "video";
  host: string;
  people: ConferencePerson[];
  started: number;
  error?: string;
};

type Tile = {
  root: HTMLElement;
  video: HTMLVideoElement;
  fallback: HTMLElement;
  fallbackName: HTMLElement;
  fallbackSub: HTMLElement;
  tag: HTMLElement;
  tagName: HTMLElement;
  tagMute: HTMLElement;
};

const SVG_NS = "http://www.w3.org/2000/svg";

function icon(paths: string[]): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "1.9");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  svg.setAttribute("aria-hidden", "true");
  for (const d of paths) {
    const p = document.createElementNS(SVG_NS, "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}

const P = {
  phone: ["M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.5 19.5 0 0 1-6-6 19.79 19.79 0 0 1-3.07-8.67A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72c.127.96.361 1.903.7 2.81a2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45c.907.339 1.85.573 2.81.7A2 2 0 0 1 22 16.92z"],
  phoneDown: ["M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-3.33-2.67m-2.67-3.34a19.79 19.79 0 0 1-3.07-8.63A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91", "M23 1 1 23"],
  mic: ["M12 1a3 3 0 0 0-3 3v8a3 3 0 0 0 6 0V4a3 3 0 0 0-3-3z", "M19 10v2a7 7 0 0 1-14 0v-2", "M12 19v4", "M8 23h8"],
  micOff: ["M2 2l20 20", "M18.89 13.23A7.12 7.12 0 0 0 19 12v-2", "M5 10v2a7 7 0 0 0 12 5.32", "M15 9.34V4a3 3 0 0 0-5.94-.6", "M9 9v3a3 3 0 0 0 5.12 2.12", "M12 19v4", "M8 23h8"],
  video: ["M23 7l-7 5 7 5V7z", "M14 5H3a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2z"],
  videoOff: ["M2 2l20 20", "M16 16v1a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2m5.66 0H14a2 2 0 0 1 2 2v3.34l1 1L23 7v10"],
  min: ["M8 3v3a2 2 0 0 1-2 2H3", "M21 8h-3a2 2 0 0 1-2-2V3", "M3 16h3a2 2 0 0 1 2 2v3", "M16 21v-3a2 2 0 0 1 2-2h3"],
  exp: ["M8 3H5a2 2 0 0 0-2 2v3", "M21 8V5a2 2 0 0 0-2-2h-3", "M3 16v3a2 2 0 0 0 2 2h3", "M16 21h3a2 2 0 0 0 2-2v-3"],
  full: ["M8 3H5a2 2 0 0 0-2 2v3", "M21 8V5a2 2 0 0 0-2-2h-3", "M3 16v3a2 2 0 0 0 2 2h3", "M16 21h3a2 2 0 0 0 2-2v-3"],
  x: ["M18 6 6 18", "M6 6l12 12"],
  chat: ["M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"],
};

function el<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text?: string): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text !== undefined) node.textContent = text;
  return node;
}

function setText(node: HTMLElement, text: string): void {
  if (node.textContent !== text) node.textContent = text;
}

function makeBtn(cls: string, fn: () => void): HTMLButtonElement {
  const b = el("button", cls);
  b.type = "button";
  b.addEventListener("click", fn);
  return b;
}

function pad2(n: number): string {
  return n < 10 ? "0" + n : String(n);
}

function durationText(started: number): string {
  const sec = Math.max(0, Math.floor((Date.now() - (started > 0 ? started : Date.now())) / 1000));
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  return h > 0 ? `${h}:${pad2(m)}:${pad2(s)}` : `${pad2(m)}:${pad2(s)}`;
}

function setVideoIcon(container: HTMLElement, paths: string[]): void {
  container.replaceChildren(icon(paths));
}

export class ConferenceView {
  private locale: ConferenceLocale;
  private onAction: (name: ConferenceAction) => void;
  private root: HTMLElement;
  private model?: ConferenceModel;
  private destroyed = false;
  private tiles = new Map<string, Tile>();
  private tickTimer: number;

  private inviteEl: HTMLElement;
  private inviteBadge: HTMLElement;
  private inviteTitle: HTMLElement;
  private inviteHost: HTMLElement;
  private inviteCount: HTMLElement;
  private inviteNames: HTMLElement;
  private inviteError: HTMLElement;
  private inviteJoinBtn: HTMLButtonElement;
  private inviteLaterBtn: HTMLButtonElement;
  private inviteJoinLabel: HTMLSpanElement;
  private inviteLaterLabel: HTMLSpanElement;

  private availableEl: HTMLElement;
  private availTitle: HTMLElement;
  private availSub: HTMLElement;
  private availJoinBtn: HTMLButtonElement;

  private prepEl: HTMLElement;
  private prepBadge: HTMLElement;
  private prepTitle: HTMLElement;
  private prepText: HTMLElement;
  private prepError: HTMLElement;
  private prepCancelBtn: HTMLButtonElement;

  private activeEl: HTMLElement;
  private topTitle: HTMLElement;
  private topCount: HTMLElement;
  private topTime: HTMLElement;
  private activeError: HTMLElement;
  private gridEl: HTMLElement;
  private micBtn: HTMLButtonElement;
  private micCircle: HTMLElement;
  private micLabel: HTMLElement;
  private camBtn: HTMLButtonElement;
  private camCircle: HTMLElement;
  private camLabel: HTMLElement;
  private minBtn: HTMLButtonElement;
  private minLabel: HTMLElement;
  private fullBtn: HTMLButtonElement;
  private fullLabel: HTMLElement;
  private leaveBtn: HTMLButtonElement;
  private leaveLabel: HTMLElement;

  private minBar: HTMLElement;
  private minTitle: HTMLElement;
  private minTime: HTMLElement;
  private minMicBtn: HTMLButtonElement;
  private minExpandBtn: HTMLButtonElement;
  private minLeaveBtn: HTMLButtonElement;

  constructor(locale: ConferenceLocale, action: (name: ConferenceAction) => void, chatButton:HTMLButtonElement) {
    this.locale = locale;
    this.onAction = action;
    this.root = el("div", "qdc-root");

    this.inviteEl = el("section", "qdc-card");
    this.inviteEl.setAttribute("role", "dialog");
    const iHead = el("div", "qdc-card-head");
    this.inviteBadge = el("div", "qdc-mode-badge");
    const iHeadText = el("div", "qdc-avail-text");
    this.inviteTitle = el("h2", "qdc-card-title");
    const iHostRow = el("div", "qdc-card-sub");
    this.inviteHost = el("span");
    iHostRow.append(this.inviteHost);
    iHeadText.append(this.inviteTitle, iHostRow);
    iHead.append(this.inviteBadge, iHeadText);
    const iMeta = el("div", "qdc-card-meta");
    this.inviteCount = el("span");
    this.inviteNames = el("div", "qdc-names-preview");
    iMeta.append(this.inviteCount);
    this.inviteError = el("div", "qdc-error");
    this.inviteError.setAttribute("role", "status");
    const iBtns = el("div", "qdc-card-btns");
    this.inviteLaterBtn = makeBtn("qdc-btn qdc-btn-ghost", () => this.emit("dismiss"));
    this.inviteLaterLabel = el("span");
    this.inviteLaterBtn.append(this.inviteLaterLabel);
    this.inviteJoinBtn = makeBtn("qdc-btn qdc-btn-green", () => this.emit("join"));
    this.inviteJoinLabel = el("span");
    this.inviteJoinBtn.append(icon(P.phone), this.inviteJoinLabel);
    iBtns.append(this.inviteLaterBtn, this.inviteJoinBtn);
    this.inviteEl.append(iHead, iMeta, this.inviteNames, this.inviteError, iBtns);
    this.inviteEl.hidden = true;

    this.availableEl = el("section", "qdc-available");
    this.availableEl.setAttribute("role", "region");
    const dot = el("span", "qdc-dot");
    dot.setAttribute("aria-hidden", "true");
    const aText = el("div", "qdc-avail-text");
    this.availTitle = el("strong");
    this.availSub = el("small");
    aText.append(this.availTitle, this.availSub);
    this.availJoinBtn = makeBtn("qdc-avail-join", () => this.emit("join"));
    this.availableEl.addEventListener("click", (event) => {
      if (!(event.target instanceof Element && event.target.closest("button"))) this.emit("join");
    });
    this.availableEl.append(dot, aText, this.availJoinBtn);
    this.availableEl.hidden = true;

    this.prepEl = el("section", "qdc-card");
    this.prepEl.setAttribute("role", "dialog");
    this.prepEl.setAttribute("aria-live", "polite");
    const pHead = el("div", "qdc-card-head");
    this.prepBadge = el("div", "qdc-mode-badge qdc-preparing-icon");
    const pHeadText = el("div", "qdc-avail-text");
    this.prepTitle = el("h2", "qdc-card-title");
    this.prepText = el("div", "qdc-card-sub");
    pHeadText.append(this.prepTitle, this.prepText);
    pHead.append(this.prepBadge, pHeadText);
    this.prepError = el("div", "qdc-error");
    this.prepError.setAttribute("role", "status");
    const pBtns = el("div", "qdc-card-btns");
    this.prepCancelBtn = makeBtn("qdc-btn", () => this.emit("leave"));
    pBtns.append(this.prepCancelBtn);
    this.prepEl.append(pHead, this.prepError, pBtns);
    this.prepEl.hidden = true;

    this.activeEl = el("section", "qdc-stage-view");
    this.activeEl.setAttribute("role", "dialog");
    this.activeEl.setAttribute("aria-modal", "true");
    const topBar = el("div", "qdc-topbar");
    this.topTitle = el("span");
    this.topCount = el("span");
    this.topTime = el("time", "qdc-topbar-time");
    const sep1 = el("span", "qdc-topbar-sep", "·");
    const sep2 = el("span", "qdc-topbar-sep", "·");
    sep1.setAttribute("aria-hidden", "true");
    sep2.setAttribute("aria-hidden", "true");
    topBar.append(this.topTitle, sep1, this.topCount, sep2, this.topTime,chatButton);
    this.activeError = el("div", "qdc-stage-error");
    this.activeError.setAttribute("role", "status");
    this.gridEl = el("div", "qdc-grid");

    const ctrlBar = el("div", "qdc-ctrl-bar");
    this.micBtn = makeBtn("qdc-ctrl qdc-ctrl-mic", () => this.emit("mic"));
    this.micCircle = el("span", "qdc-ctrl-circle");
    this.micLabel = el("small");
    this.micBtn.append(this.micCircle, this.micLabel);

    this.camBtn = makeBtn("qdc-ctrl qdc-ctrl-cam", () => this.emit("camera"));
    this.camCircle = el("span", "qdc-ctrl-circle");
    this.camLabel = el("small");
    this.camBtn.append(this.camCircle, this.camLabel);

    this.minBtn = makeBtn("qdc-ctrl qdc-ctrl-min", () => this.emit("minimize"));
    const minCircle = el("span", "qdc-ctrl-circle");
    minCircle.append(icon(P.chat));
    this.minLabel = el("small");
    this.minBtn.append(minCircle, this.minLabel);

    this.fullBtn = makeBtn("qdc-ctrl qdc-ctrl-full", () => this.emit("fullscreen"));
    const fullCircle = el("span", "qdc-ctrl-circle");
    fullCircle.append(icon(P.full));
    this.fullLabel = el("small");
    this.fullBtn.append(fullCircle, this.fullLabel);

    this.leaveBtn = makeBtn("qdc-ctrl qdc-ctrl-end qdc-leave", () => this.emit("leave"));
    const leaveCircle = el("span", "qdc-ctrl-circle");
    leaveCircle.append(icon(P.phoneDown));
    this.leaveLabel = el("small");
    this.leaveBtn.append(leaveCircle, this.leaveLabel);

    ctrlBar.append(this.micBtn, this.camBtn, this.minBtn, this.fullBtn, this.leaveBtn);
    this.activeEl.append(topBar, this.activeError, this.gridEl, ctrlBar);
    this.activeEl.hidden = true;

    this.minBar = el("section", "qdc-min-bar");
    this.minBar.setAttribute("role", "region");
    const minInfo = el("div", "qdc-min-info");
    const minDot = el("span", "qdc-dot");
    minDot.setAttribute("aria-hidden", "true");
    this.minTitle = el("span");
    this.minTime = el("span", "qdc-min-time");
    minInfo.append(minDot, this.minTitle, this.minTime);
    const minActions = el("div", "qdc-min-actions");
    this.minMicBtn = makeBtn("qdc-mini-btn qdc-min-mic", () => this.emit("mic"));
    this.minExpandBtn = makeBtn("qdc-mini-btn qdc-min-expand", () => this.emit("expand"));
    this.minExpandBtn.append(icon(P.exp));
    this.minLeaveBtn = makeBtn("qdc-mini-btn qdc-mini-btn-danger qdc-min-leave", () => this.emit("leave"));
    this.minLeaveBtn.append(icon(P.phoneDown));
    minActions.append(this.minMicBtn, this.minExpandBtn, this.minLeaveBtn);
    this.minBar.addEventListener("click", (event) => {
      if (!(event.target instanceof Element && event.target.closest("button"))) this.emit("expand");
    });
    this.minBar.append(minInfo, minActions);
    this.minBar.hidden = true;

    this.root.append(this.inviteEl, this.availableEl, this.prepEl, this.activeEl, this.minBar);
    document.body.append(this.root);

    this.tickTimer = window.setInterval(() => this.tick(), 1000);
  }

  render(model: ConferenceModel): void {
    if (this.destroyed) return;
    this.model = model;
    const phase = model.phase;
    this.inviteEl.hidden = phase !== "invited";
    this.availableEl.hidden = phase !== "available";
    this.prepEl.hidden = phase !== "preparing";
    this.activeEl.hidden = phase !== "active";
    this.minBar.hidden = phase !== "minimized";

    if (phase !== "active" && phase !== "minimized" && this.tiles.size) {
      this.reconcileTiles({...model,people:[]});
    }
    if (phase === "idle") return;

    const t = (key: ConferenceTextKey, n?: number) => conferenceText(this.locale, key, n);
    const modeTitle = t(model.mode === "video" ? "videoTitle" : "voiceTitle");

    if (phase === "invited") {
      this.inviteEl.setAttribute("aria-label", t(model.mode === "video" ? "invitedVideoTitle" : "invitedVoiceTitle"));
      this.inviteBadge.replaceChildren(icon(model.mode === "video" ? P.video : P.phone));
      setText(this.inviteTitle, t(model.mode === "video" ? "invitedVideoTitle" : "invitedVoiceTitle"));
      setText(this.inviteHost, model.host ? `${t("host")} · ${model.host}` : modeTitle);
      const n = model.people.length;
      setText(this.inviteCount, n > 0 ? t("peopleInCall", n) : modeTitle);
      const others = model.people.filter((p) => !p.self).map((p) => p.name).filter(Boolean);
      setText(this.inviteNames, others.join(this.locale === "zh" || this.locale === "ja" ? "、" : ", "));
      this.renderError(this.inviteError, model.error);
      setText(this.inviteJoinLabel, t("join"));
      setText(this.inviteLaterLabel, t("later"));
      this.inviteLaterBtn.title = t("later");
      this.inviteJoinBtn.title = t("join");
    } else if (phase === "available") {
      this.availableEl.setAttribute("aria-label", t(model.mode === "video" ? "ongoingVideo" : "ongoingVoice"));
      setText(this.availTitle, t(model.mode === "video" ? "ongoingVideo" : "ongoingVoice"));
      const n = model.people.length;
      const names = model.people.map((p) => p.name).filter(Boolean).slice(0, 3).join(this.locale === "zh" || this.locale === "ja" ? "、" : ", ");
      setText(this.availSub, names ? `${t("peopleUnit", n)} · ${names}` : t("peopleUnit", n));
      setText(this.availJoinBtn, t("join"));
      this.availJoinBtn.title = t("join");
    } else if (phase === "preparing") {
      this.prepEl.setAttribute("aria-label", modeTitle);
      this.prepBadge.replaceChildren(icon(P.phone));
      setText(this.prepTitle, modeTitle);
      setText(this.prepText, t("preparing"));
      this.renderError(this.prepError, model.error);
      setText(this.prepCancelBtn, t("cancel"));
      this.prepCancelBtn.title = t("cancel");
    } else if (phase === "active" || phase === "minimized") {
      const count = model.people.length;
      if (phase === "active") {
        setText(this.topTitle, modeTitle);
        setText(this.topCount, t("peopleUnit", count));
        setText(this.topTime, durationText(model.started));
        this.topTime.setAttribute("aria-label", durationText(model.started));
        this.renderError(this.activeError, model.error);
        this.activeEl.setAttribute("aria-label", `${modeTitle} (${t("peopleUnit", count)})`);
        this.reconcileTiles(model);

        const self = model.people.find((p) => p.self);
        const muted = Boolean(self?.muted);
        const camOff = Boolean(self?.cameraOff);
        setVideoIcon(this.micCircle, muted ? P.micOff : P.mic);
        this.micBtn.setAttribute("aria-pressed", String(muted));
        setText(this.micLabel, t(muted ? "unmute" : "mute"));
        this.micBtn.setAttribute("aria-label", this.micLabel.textContent || "");
        this.micBtn.title = this.micLabel.textContent || "";

        this.camBtn.hidden = model.mode !== "video";
        setVideoIcon(this.camCircle, camOff ? P.videoOff : P.video);
        this.camBtn.setAttribute("aria-pressed", String(camOff));
        setText(this.camLabel, t(camOff ? "cameraOn" : "cameraOff"));
        this.camBtn.setAttribute("aria-label", this.camLabel.textContent || "");
        this.camBtn.title = this.camLabel.textContent || "";

        setText(this.minLabel, t("minimizeChat"));
        this.minBtn.setAttribute("aria-label", t("minimizeHint"));
        this.minBtn.title = t("minimizeHint");
        setText(this.fullLabel, t("fullscreen"));
        this.fullBtn.setAttribute("aria-label", t("fullscreen"));
        this.fullBtn.title = t("fullscreen");
        setText(this.leaveLabel, t("leave"));
        this.leaveBtn.setAttribute("aria-label", t("leave"));
        this.leaveBtn.title = t("leave");
      } else {
        setText(this.minTitle, `${modeTitle} · ${count}`);
        setText(this.minTime, durationText(model.started));
        const self = model.people.find((p) => p.self);
        const muted = Boolean(self?.muted);
        setVideoIcon(this.minMicBtn, muted ? P.micOff : P.mic);
        this.minMicBtn.setAttribute("aria-pressed", String(muted));
        this.minMicBtn.setAttribute("aria-label", t(muted ? "unmute" : "mute"));
        this.minMicBtn.title = t(muted ? "unmute" : "mute");
        this.minExpandBtn.setAttribute("aria-label", t("expand"));
        this.minExpandBtn.title = t("expand");
        this.minLeaveBtn.setAttribute("aria-label", t("leave"));
        this.minLeaveBtn.title = t("leave");
      }
    }
  }

  destroy(): void {
    if (this.destroyed) return;
    this.destroyed = true;
    window.clearInterval(this.tickTimer);
    for (const tile of this.tiles.values()) {
      try { tile.video.pause(); tile.video.srcObject = null; } catch { /* safe teardown */ }
    }
    this.tiles.clear();
    this.model = undefined;
    this.root.remove();
  }

  private emit(name: ConferenceAction): void {
    if (this.destroyed) return;
    this.onAction(name);
  }

  private renderError(elm: HTMLElement, error?: string): void {
    const text = typeof error === "string" ? error.trim() : "";
    elm.hidden = !text;
    setText(elm, text);
  }

  private reconcileTiles(model: ConferenceModel): void {
    this.gridEl.dataset.count = String(model.people.length);
    this.gridEl.dataset.mode = model.mode;
    const seen = new Set<string>();
    const ordered: HTMLElement[] = [];

    for (const person of model.people) {
      if (seen.has(person.id)) continue;
      seen.add(person.id);
      let tile = this.tiles.get(person.id);
      if (!tile) {
        tile = this.createTile(person.id);
        this.tiles.set(person.id, tile);
      }
      this.updateTile(tile, person, model.mode);
      ordered.push(tile.root);
    }

    for (const [id, tile] of this.tiles) {
      if (!seen.has(id)) {
        try { tile.video.pause(); tile.video.srcObject = null; } catch { /* detached safely */ }
        tile.root.remove();
        this.tiles.delete(id);
      }
    }

    let cursor: ChildNode | null = this.gridEl.firstChild;
    for (const node of ordered) {
      if (node !== cursor) this.gridEl.insertBefore(node, cursor);
      else cursor = cursor.nextSibling;
    }
  }

  private createTile(id: string): Tile {
    const root = el("div", "qdc-tile");
    root.dataset.personId = id;
    const video = el("video", "qdc-video");
    video.autoplay = true;
    video.muted = true;
    video.playsInline = true;
    video.setAttribute("muted", "");
    video.setAttribute("autoplay", "");
    video.setAttribute("playsinline", "");

    const fallback = el("div", "qdc-tile-fallback");
    const avatar = el("div", "qdc-avatar");
    const fallbackName = el("strong", "qdc-fallback-name");
    const fallbackSub = el("div", "qdc-fallback-sub");
    fallback.append(avatar, fallbackName, fallbackSub);

    const tag = el("div", "qdc-tile-tag");
    const tagName = el("span", "qdc-tile-name");
    const tagMute = el("span", "qdc-tag-icon");
    tag.append(tagName, tagMute);

    root.append(video, fallback, tag);
    video.addEventListener("playing", () => {
      const t = this.tiles.get(id);
      if (t && t.video === video) this.refreshOverlayForVideo(t, this.model?.mode ?? "audio", video);
    });

    return { root, video, fallback, fallbackName, fallbackSub, tag, tagName, tagMute };
  }

  private refreshOverlayForVideo(tile: Tile, mode: "audio" | "video", video: HTMLVideoElement): void {
    const p = tile.root.dataset;
    const mutedAttr = p.camOff === "1";
    const offAttr = p.conn === "0";
    const hasVideo = mode === "video" && !mutedAttr && !offAttr && Array.from(video.srcObject instanceof MediaStream ? video.srcObject.getVideoTracks() : []).some((t) => t.readyState === "live" && !t.muted);
    tile.fallback.hidden = hasVideo;
    tile.tag.hidden = !hasVideo;
  }

  private updateTile(tile: Tile, person: ConferencePerson, mode: "audio" | "video"): void {
    tile.video.muted = true;
    const stream = person.stream ?? null;
    if (tile.video.srcObject !== stream) {
      tile.video.srcObject = stream;
      if (stream) void tile.video.play().catch(() => undefined);
    }

    tile.root.classList.toggle("qdc-tile-audio", mode === "audio");
    tile.root.classList.toggle("qdc-self", person.self);
    tile.root.classList.toggle("qdc-muted", person.muted);
    tile.root.classList.toggle("qdc-cam-off", person.cameraOff);
    tile.root.classList.toggle("qdc-offline", !person.connected);
    tile.root.dataset.camOff = person.cameraOff ? "1" : "0";
    tile.root.dataset.conn = person.connected ? "1" : "0";

    setText(tile.tagName, person.self ? `${person.name} (${conferenceText(this.locale, "you")})` : person.name);
    tile.tagMute.hidden = !person.muted;
    if (person.muted) setVideoIcon(tile.tagMute, P.micOff);

    const avatar = tile.fallback.querySelector(".qdc-avatar") as HTMLElement;
    setText(avatar, Array.from(person.name.trim())[0]?.toUpperCase() || "?");
    setText(tile.fallbackName, person.self ? `${person.name} (${conferenceText(this.locale, "you")})` : person.name);

    const liveVideo = Boolean(stream?.getVideoTracks().some((tr) => tr.readyState === "live" && !tr.muted));
    const hasVideo = mode === "video" && !person.cameraOff && person.connected && liveVideo;
    tile.fallback.hidden = hasVideo;

    let sub = "";
    if (!person.connected) sub = conferenceText(this.locale, "peerConnecting");
    else if (person.muted) sub = conferenceText(this.locale, "micMuted");
    else if (mode === "video" && person.cameraOff) sub = conferenceText(this.locale, "camOff");
    setText(tile.fallbackSub, sub);
    tile.tag.hidden = !hasVideo;
  }

  private tick(): void {
    if (this.destroyed || !this.model) return;
    const m = this.model;
    if (m.phase === "active") {
      setText(this.topTime, durationText(m.started));
    } else if (m.phase === "minimized") {
      setText(this.minTime, durationText(m.started));
    }
  }
}
