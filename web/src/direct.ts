export type Signal = { description?: RTCSessionDescriptionInit; candidate?: RTCIceCandidateInit };
type Meta = { kind: "file"; name: string; size: number };
type Control = Meta | { kind: "ack"; offset: number } | { kind: "done" | "cancel" };
type Sink = { write(bytes: Uint8Array<ArrayBuffer>): Promise<void>; close(): Promise<void>; abort(): Promise<void> };
type Callbacks = {
 signal(data: Signal): void;
 status(name: string): void;
 progress(bytes: number, total: number): void;
 incoming(meta: Meta, accept: () => Promise<void>, cancel: () => void): void;
 save(name: string, blob: Blob): void;
};
type PickerFile = { createWritable(): Promise<{ write(bytes: Uint8Array<ArrayBuffer>): Promise<void>; close(): Promise<void>; abort(): Promise<void> }> };
const picker = (window as Window & { showSaveFilePicker?: (options: { suggestedName: string }) => Promise<PickerFile> }).showSaveFilePicker;
const chunkSize = 32 * 1024;
const memoryLimit = 40_000_000;
const maxPending = 1024 * 1024;
const maxReceivePending = 2 * 1024 * 1024;
let activeReceives=0;
export class DirectTransfer {
 private connection?: RTCPeerConnection;
 private channel?: RTCDataChannel;
 private candidates: RTCIceCandidateInit[] = [];
 private verified = false;
 private stopped = false;
 private paused = false;
 private active = false;
 private sending = false;
 private position = 0;
 private confirmed = 0;
 private receiveChain = Promise.resolve();
 private receiveBytes=0;
 private receiveFrames=0;
 private accepting=false;
 private receiveSlot=false;
 private sentThrough=0;
 private meta?: Meta;
 private sink?: Sink;
 private finished = false;
 private receiveOffset = 0;
 private reconnect?: number;
 private reconnectDeadline?: number;
 private retryNotice = false;
 private acknowledgements = 0;
 private lastProgress = 0;

 constructor(private file: File | undefined, private hooks: Callbacks, private initiatesProbe = false, private connectionOnly = false) {}
 private refresh() {
  const connection = this.connection;
  if (!connection || this.stopped) return;
  const state = connection.iceConnectionState;
  if (state === "disconnected" || state === "failed") {
   this.verified = false;
   this.paused = true;
   if (this.connectionOnly) this.hooks.status("directAway");
   if (this.active) {
    this.hooks.status("directAway");
    if (!this.reconnectDeadline) this.reconnectDeadline = window.setTimeout(() => this.stop("expired"), 120000);
    if (this.file && !this.reconnect) {
     this.reconnect = window.setTimeout(() => {
      this.reconnect = undefined;
      if (this.stopped || !this.paused) return;
      if (this.channel?.readyState === "closed" || this.connection?.connectionState === "closed") {
       this.replace();
      }
      void this.offer(true).catch(() => undefined);
     }, state === "failed" ? 400 : 2200);
    }
   }
  } else if (state === "connected" || state === "completed") {
   void this.check().catch(()=>false);
  }
 }
 private replace() {
  this.connection?.close();
  this.position = this.confirmed;
  this.paused = false;
  this.verified = false;
  this.channel = undefined;
  const stun = document.getElementById("app")?.dataset.stun;
  this.connection = new RTCPeerConnection({ iceServers: stun ? [{ urls: "stun:" + stun }] : [] });
  const pc = this.connection;
  pc.onicecandidate = (event) => {
   if (event.candidate) this.hooks.signal({ candidate: event.candidate.toJSON() });
  };
  pc.oniceconnectionstatechange = () => this.refresh();
  pc.ondatachannel = (event) => this.install(event.channel);
  if (this.file || this.initiatesProbe) this.install(pc.createDataChannel("delivery", { ordered: true }));
 }
 async offer(restart = false) {
  if (!this.connection) this.replace();
  const pc = this.connection!;
  await pc.setLocalDescription(await pc.createOffer({ iceRestart: restart }));
  if (pc.localDescription) this.hooks.signal({ description: pc.localDescription.toJSON() });
 }
 async signal(data: Signal) {
  if (this.stopped) return;
  if (!this.connection) this.replace();
  let pc = this.connection!;
  if (data.description?.type === "offer" && (pc.connectionState === "closed" || this.channel?.readyState === "closed")) {
   this.replace();
   pc = this.connection!;
  }
  if (data.description) {
   await pc.setRemoteDescription(data.description);
   for (const c of this.candidates.splice(0)) await pc.addIceCandidate(c).catch(() => undefined);
   if (data.description.type === "offer") {
    await pc.setLocalDescription(await pc.createAnswer());
    if (pc.localDescription) this.hooks.signal({ description: pc.localDescription.toJSON() });
   }
  }
  if (data.candidate) {
   if (pc.remoteDescription) await pc.addIceCandidate(data.candidate).catch(() => undefined);
   else if (this.candidates.length < 64) this.candidates.push(data.candidate);
  }
 }
 private install(channel: RTCDataChannel) {
  if(channel.label!=="delivery" || (this.channel&&this.channel!==channel&&this.channel.readyState!=="closed")){
   channel.close();
   return;
  }
  this.channel = channel;
  channel.binaryType = "arraybuffer";
  channel.bufferedAmountLowThreshold = maxPending / 2;
  channel.onopen = () => void this.check().catch(()=>false);
  channel.onbufferedamountlow = () => void this.flush();
  channel.onclose = () => {
   if (this.connectionOnly && !this.stopped) this.hooks.status("directAway");
   if (!this.finished && !this.stopped && this.active) {
    this.verified = false;
    this.paused = true;
    this.hooks.status("directAway");
    if (!this.reconnectDeadline) this.reconnectDeadline = window.setTimeout(() => this.stop("expired"),120000);
    if (this.file && !this.reconnect) this.reconnect = window.setTimeout(() => {
     this.reconnect = undefined;
     if (!this.stopped && !this.finished) { this.replace(); void this.offer().catch(() => undefined); }
    }, 1600);
   }
  };
  channel.onmessage = (event: MessageEvent<string | ArrayBuffer>) => {
   if(this.stopped||this.finished||this.channel!==channel)return;
   const data=event.data;
   const size=typeof data==="string"?data.length*2:data.byteLength;
   const frameLimit=typeof data==="string"?4096:chunkSize+8;
   if(size>frameLimit||this.receiveBytes+size>maxReceivePending||this.receiveFrames>=128){
    this.stop("downloadFailed",true);return;
   }
   this.receiveBytes+=size;this.receiveFrames++;
   this.receiveChain=this.receiveChain.then(()=>this.message(data)).catch(()=>this.stop("downloadFailed",true)).finally(()=>{
    this.receiveBytes-=size;this.receiveFrames--;
   });
  };
 }
 private async check() {
  if (!this.connection || this.channel?.readyState !== "open" || this.stopped) return false;
  const pc = this.connection;
  if (!["connected","completed"].includes(pc.iceConnectionState)) return false;
  const transport = pc.sctp?.transport.iceTransport;
  const picked = transport?.getSelectedCandidatePair?.();
  let confirmed = Boolean(picked?.local.type && picked?.remote.type && picked.local.type !== "relay" && picked.remote.type !== "relay");
  if (!picked) {
   const report = await pc.getStats();
   report.forEach((s) => {
    if (s.type !== "transport" || !s.selectedCandidatePairId) return;
    const pair = report.get(s.selectedCandidatePairId);
    const local = pair && report.get(pair.localCandidateId);
    const remote = pair && report.get(pair.remoteCandidateId);
    if (local?.candidateType && remote?.candidateType && local.candidateType !== "relay" && remote.candidateType !== "relay") confirmed = true;
   });
  }
  if (!confirmed || this.connection !== pc || this.stopped) return false;
  const announce = !this.verified || this.paused;
  this.verified = true;
  this.paused = false;
  if (this.reconnectDeadline) { clearTimeout(this.reconnectDeadline); this.reconnectDeadline = undefined; }
  if (announce) {
   this.hooks.status("directReady");
   if (this.active && this.file) this.sendMeta();
   if (this.sink) this.control({ kind:"ack", offset:this.receiveOffset });
  }
  return true;
 }
 async waitForDirect(ms: number) {
  const deadline=Date.now()+ms;
  while (Date.now()<deadline&&!this.stopped) {
   if (await this.check().catch(() => false)) return true;
   await new Promise((resolve)=>setTimeout(resolve,180));
  }
  return false;
 }
 start() { this.active=true;this.sendMeta(); }
 private sendMeta() {
  if (this.file) this.control({ kind:"file",name:this.file.name,size:this.file.size });
 }
 private control(data: Control) {
  if (this.channel?.readyState === "open") this.channel.send(JSON.stringify(data));
 }
 private releaseReceive(){
  if(this.receiveSlot){this.receiveSlot=false;activeReceives--;}
 }
 private async accept(meta: Meta) {
  if (this.stopped || this.finished || this.sink || this.accepting) return;
  if(activeReceives>=3)throw new Error("directReceiveBusy");
  this.accepting=true;
  this.receiveSlot=true;activeReceives++;
  if (picker) {
   try{
    const handle = await picker.call(window, { suggestedName: meta.name });
    if(this.stopped){this.releaseReceive();return;}
    const sink=await handle.createWritable();
    if(this.stopped){await sink.abort();this.releaseReceive();return;}
    this.sink=sink;
   }catch(error){this.releaseReceive();throw error;}
   finally{this.accepting=false;}
  } else {
   this.accepting=false;
   if (meta.size > memoryLimit) { this.stop("directOnly", true); return; }
   const pieces: Uint8Array<ArrayBuffer>[]=[];
   this.sink={
    write: async (bytes) => {pieces.push(bytes);},
    close: async () => this.hooks.save(meta.name,new Blob(pieces)),
    abort: async () => {pieces.length=0;},
   };
  }
  this.active = true;
  this.control({kind:"ack",offset:this.receiveOffset});
  if (!meta.size) await this.completeReceive();
 }
 private async completeReceive() {
  if (this.finished || this.stopped) return;
  await this.sink?.close();
  this.finished=true;
  this.releaseReceive();
  this.hooks.status("done");
  this.control({kind:"done"});
 }
 private async message(data: string | ArrayBuffer) {
  if (this.stopped) return;
  if (typeof data==="string") {
   if (data.length>2048) return;
   const msg=JSON.parse(data) as Control|null;
   if(!msg||typeof msg!=="object")throw new Error("downloadFailed");
   if (msg.kind==="cancel") {this.stop("cancelled");return;}
   if (msg.kind==="file"&&!this.file&&typeof msg.name==="string"&&msg.name.length>0&&msg.name.length<=550&&!/[\\/\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]/.test(msg.name)&&msg.name!=="."&&msg.name!==".."&&Number.isSafeInteger(msg.size)&&msg.size>=0) {
    if (!await this.check()) return;
    if (this.finished) {this.control({kind:"done"});return;}
    if (this.sink) {this.control({kind:"ack",offset:this.receiveOffset});return;}
    if (this.retryNotice) return;
    this.retryNotice=true;
    this.meta=msg;
    this.active=true;
    this.hooks.incoming(msg,()=>this.accept(msg),()=>this.stop("cancelled",true));
   }
   if (msg.kind==="ack"&&this.file&&Number.isSafeInteger(msg.offset)&&msg.offset>=0&&msg.offset<=this.sentThrough) {
    this.confirmed=msg.offset;
    this.position=Math.max(this.position,msg.offset);
    if (this.paused) this.position=msg.offset;
    this.report(this.confirmed,this.file.size);
    if (this.verified) void this.flush();
   }
   if (msg.kind==="done"&&this.file&&this.confirmed===this.file.size) {
    this.finished=true;this.hooks.progress(this.file.size,this.file.size);this.hooks.status("done");
    window.setTimeout(()=>this.connection?.close(),800);
   }
   return;
  }
  if (!this.sink||this.finished||!this.meta||data.byteLength<=8) return;
  const offset=Number(new DataView(data).getBigUint64(0));
  const bytes=new Uint8Array(data,8);
  if (offset<this.receiveOffset) {this.control({kind:"ack",offset:this.receiveOffset});return;}
  if (offset!==this.receiveOffset||this.receiveOffset+bytes.length>this.meta.size) {this.stop("downloadFailed",true);return;}
  await this.sink.write(bytes);
  this.receiveOffset+=bytes.length;
  this.report(this.receiveOffset,this.meta.size);
  this.acknowledgements++;
  if (this.acknowledgements>=8||this.receiveOffset===this.meta.size) {
   this.acknowledgements=0;
   this.control({kind:"ack",offset:this.receiveOffset});
  }
  if (this.receiveOffset===this.meta.size) await this.completeReceive();
 }
 private report(n:number,total:number) {
  if (n===total||performance.now()-this.lastProgress>80) {this.lastProgress=performance.now();this.hooks.progress(n,total);}
 }
 private async flush() {
  if (this.sending||!this.file||!this.verified||this.stopped||this.finished) return;
  this.sending=true;
  try {
   while (!this.paused&&this.channel?.readyState==="open"&&this.channel.bufferedAmount<maxPending&&this.position-this.confirmed<maxPending&&this.position<this.file.size) {
    const offset=this.position;
    const data=await this.file.slice(offset,offset+chunkSize).arrayBuffer();
    if (this.paused||this.channel?.readyState!=="open") break;
    const frame=new Uint8Array(data.byteLength+8);
    new DataView(frame.buffer).setBigUint64(0,BigInt(offset));
    frame.set(new Uint8Array(data),8);
    this.channel.send(frame);
    this.position+=data.byteLength;
    this.sentThrough=Math.max(this.sentThrough,this.position);
   }
  } catch {
   this.paused=true;this.hooks.status("directAway");
  } finally {this.sending=false;}
 }
 stop(reason="cancelled", notify=false) {
  if (this.stopped||this.finished) return;
  if (notify) this.control({kind:"cancel"});
  this.stopped=true;
  clearTimeout(this.reconnect);clearTimeout(this.reconnectDeadline);
  void this.sink?.abort().catch(()=>undefined);
  this.releaseReceive();
  this.connection?.close();this.hooks.status(reason);
 }
}
