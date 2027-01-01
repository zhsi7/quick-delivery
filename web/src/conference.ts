import { ConferenceView, type ConferenceModel } from "./conference-view";
import { callText, type CallLocale, type CallTextKey } from "./call-i18n";
import { makePair, mediaErrorKey } from "./calls";

type Mode = "audio" | "video";
type Person = { id:string; name:string; muted:boolean; cameraOff:boolean };
type Roster = { kind:"state"; mode:Mode; people:Person[]; joined:boolean };
type Signal = {kind:"offer"|"answer";sdp:string} | {kind:"ice";candidate:RTCIceCandidateInit};
export type ConferenceEvent = {
  type:"conference"; pair:string; from?:string;
  data: Roster | Signal | {kind:"busy"} | {kind:"ended"};
};
type Peer = {
  pc:RTCPeerConnection;
  stream:MediaStream;
  audio:HTMLAudioElement;
  pending:RTCIceCandidateInit[];
  chain:Promise<void>;
  retry?:number;
};
const labels = {
  zh:["房间语音","房间视频","点按开启声音"],
  en:["Room voice","Room video","Play audio"],
  fr:["Appel de groupe","Vidéo de groupe","Activer le son"],
  ja:["音声グループ通話","ビデオグループ通話","音声を再生"],
  ru:["Групповой звонок","Видеовстреча","Включить звук"],
};

export class Conference {
  readonly controls=document.createElement("div");
  private readonly view:ConferenceView;
  private readonly audioUnlock=document.createElement("button");
  private readonly peers=new Map<string,Peer>();
  private phase:ConferenceModel["phase"]="idle";
  private mode:Mode="audio";
  private pair="";
  private roster:Person[]=[];
  private stream?:MediaStream;
  private started=0;
  private ready=false;
  private attempt=0;
  private timer?:number;
  private muted=false;
  private cameraOff=false;
  private destroyed=false;
  private ownsFullscreen=false;

  constructor(
    private readonly locale:CallLocale,
    private readonly self:string,
    private readonly iceServers:RTCIceServer[],
    private readonly send:(data:object)=>boolean,
    private readonly privateBusy:()=>boolean,
    private readonly report:(text:string)=>void,
    chatButton:HTMLButtonElement,
  ){
    this.view=new ConferenceView(locale,action=>this.action(action),chatButton);
    this.controls.className="room-call-actions";
    for(const mode of ["audio","video"] as const){
      const button=document.createElement("button");
      button.className="button secondary";
      button.type="button";
      button.dataset.conference=mode;
      button.textContent=labels[locale][mode==="audio"?0:1];
      button.onclick=()=>void this.enter(mode);
      this.controls.append(button);
    }
    this.audioUnlock.type="button";
    this.audioUnlock.className="button primary room-call-audio";
    this.audioUnlock.textContent=labels[locale][2];
    this.audioUnlock.hidden=true;
    this.audioUnlock.onclick=()=>{
      this.audioUnlock.hidden=true;
      for(const p of this.peers.values())this.play(p);
    };
    document.body.append(this.audioUnlock);
    this.render();
  }

  get busy(){return this.phase==="preparing"||this.phase==="active"||this.phase==="minimized";}

  update(connected:boolean){
    this.ready=connected;
    for(const b of this.controls.querySelectorAll("button"))b.disabled=!connected||this.busy;
  }

  private emit(data:object,to?:string){
    return this.send({type:"conference",pair:this.pair,to,data});
  }

  private action(name:string){
    if(name==="join" && !this.busy){void this.enter(this.mode);return;}
    if(name==="dismiss"){this.phase="available";this.render();return;}
    if(name==="leave"){this.leave();return;}
    if(!this.stream)return;
    switch(name){
      case "mic":
        this.muted=!this.muted;
        for(const t of this.stream.getAudioTracks())t.enabled=!this.muted;
        this.media();
        break;
      case "camera":
        this.cameraOff=!this.cameraOff;
        for(const t of this.stream.getVideoTracks())t.enabled=!this.cameraOff;
        this.media();
        break;
      case "minimize": this.phase="minimized";this.exitFullscreen();break;
      case "expand": this.phase="active";break;
      case "fullscreen":
        if(document.fullscreenElement)void document.exitFullscreen().catch(()=>{});
        else if(document.fullscreenEnabled)void document.documentElement.requestFullscreen().then(()=>{this.ownsFullscreen=true;}).catch(()=>{});
        break;
    }
    this.render();
  }

  private media(){
    this.emit({kind:"media",muted:this.muted,cameraOff:this.cameraOff});
  }

  private async enter(mode:Mode){
    if(this.busy||!this.ready||this.destroyed)return;
    if(this.privateBusy()){this.error("busy");return;}
    if(!window.isSecureContext){this.error("insecure");return;}
    if(!navigator.mediaDevices?.getUserMedia || typeof RTCPeerConnection==="undefined"){this.error("unsupported");return;}
    const joining=this.roster.length>0;
    if(!joining)this.pair=makePair();
    this.mode=mode;
    this.phase="preparing";
    this.render();
    const attempt=++this.attempt;
    try{
      const stream=await navigator.mediaDevices.getUserMedia({
        audio:{echoCancellation:true,noiseSuppression:true},
        video:mode==="video"?{width:{ideal:640},height:{ideal:360},frameRate:{ideal:20,max:24},facingMode:"user"}:false,
      });
      if(this.attempt!==attempt){for(const t of stream.getTracks())t.stop();return;}
      this.stream=stream;
      for(const t of stream.getTracks())t.onended=()=>this.leave("deviceLost");
      this.muted=false;
      this.cameraOff=mode==="audio";
      if(!this.emit(joining?{kind:"join"}:{kind:"start",mode})){this.leave("sendFailed");return;}
      this.timer=window.setTimeout(()=>this.leave("signalFailed"),12000);
    }catch(e){
      if(this.attempt===attempt)this.leave(mediaErrorKey(e,mode,window.isSecureContext));
    }
  }

  receive({pair,from,data}:ConferenceEvent){
    if(this.destroyed)return;
    if(data.kind==="state"){
      if(this.pair&&pair!==this.pair&&this.busy)this.release();
      const fresh=this.pair!==pair||this.phase==="idle";
      this.pair=pair;
      this.mode=data.mode;
      this.roster=data.people;
      if(data.joined && this.stream){
        clearTimeout(this.timer);
        if(this.phase==="preparing"){this.phase="active";this.started=Date.now();}
        this.syncPeers();
      }else if(data.joined){
        this.emit({kind:"leave"});
      }else if(fresh){
        this.phase=this.privateBusy()?"available":"invited";
      }else if(this.phase==="active"||this.phase==="minimized"){
        this.release();this.phase="available";
      }
      this.render();
      return;
    }
    if(pair!==this.pair)return;
    if(data.kind==="ended"){this.reset();return;}
    if(data.kind==="busy"){this.leave("busy");return;}
    if(!from)return;
    const peer=this.peers.get(from);
    if(!peer)return;
    this.queue(peer,async()=>{
      const pc=peer.pc;
      if(data.kind==="ice"){
        if(pc.remoteDescription)await pc.addIceCandidate(data.candidate).catch(()=>{});
        else if(peer.pending.length<64)peer.pending.push(data.candidate);
        return;
      }
      await pc.setRemoteDescription({type:data.kind,sdp:data.sdp});
      for(const candidate of peer.pending.splice(0))await pc.addIceCandidate(candidate).catch(()=>{});
      if(data.kind==="offer"){
        await pc.setLocalDescription(await pc.createAnswer());
        this.emit({kind:"answer",sdp:pc.localDescription!.sdp},from);
      }
    });
  }

  private syncPeers(){
    const ids=this.roster.map(p=>p.id);
    for(const [id,p] of this.peers)if(!ids.includes(id))this.drop(id,p);
    const index=ids.indexOf(this.self);
    ids.forEach((id,i)=>{
      if(id===this.self || this.peers.has(id))return;
      const pc=new RTCPeerConnection({iceServers:this.iceServers,iceTransportPolicy:"all"});
      const peer:Peer={pc,stream:new MediaStream(),audio:new Audio(),pending:[],chain:Promise.resolve()};
      this.peers.set(id,peer);
      for(const t of this.stream!.getTracks())pc.addTrack(t,this.stream!);
      pc.onicecandidate=e=>{if(e.candidate&&this.peers.get(id)===peer)this.emit({kind:"ice",candidate:e.candidate.toJSON()},id);};
      pc.ontrack=({track})=>{
        if(this.peers.get(id)!==peer)return;
        peer.stream.addTrack(track);
        track.onunmute=()=>{if(this.peers.get(id)===peer)this.render();};
        if(track.kind==="audio"){
          peer.audio.srcObject=new MediaStream([track]);
          this.play(peer);
        }
        this.render();
      };
      pc.onconnectionstatechange=()=>{
        if(this.peers.get(id)!==peer)return;
        this.render();
        if(pc.connectionState==="connected"){clearTimeout(peer.retry);return;}
        if(pc.connectionState==="failed" || pc.connectionState==="disconnected"){
          clearTimeout(peer.retry);
          peer.retry=window.setTimeout(()=>{
            if(this.peers.get(id)!==peer||pc.connectionState==="connected")return;
            if(index<i)this.offer(peer,id,true);
            peer.retry=window.setTimeout(()=>{
              if(this.peers.get(id)===peer&&pc.connectionState!=="connected")this.error("callDropped");
            },12000);
          },6000);
        }
      };
      // The earlier member offers. Both browsers see the same ordered roster.
      if(index<i)this.offer(peer,id,false);
    });
  }

  private offer(p:Peer,id:string,iceRestart:boolean){
    this.queue(p,async()=>{
      if(p.pc.signalingState!=="stable")return;
      const offer=await p.pc.createOffer({iceRestart});
      await p.pc.setLocalDescription(offer);
      if(this.peers.get(id)===p)this.emit({kind:"offer",sdp:p.pc.localDescription!.sdp},id);
    });
  }

  private queue(peer:Peer,task:()=>Promise<void>){
    peer.chain=peer.chain.then(async()=>{
      if(peer.pc.signalingState!=="closed")await task();
    }).catch(()=>{if(peer.pc.signalingState!=="closed")this.error("signalFailed");});
  }

  private play(p:Peer){
    void p.audio.play().catch(()=>{if(p.audio.srcObject)this.audioUnlock.hidden=false;});
  }

  private render(error?:string){
    if(this.destroyed)return;
    this.controls.hidden=this.roster.length>0;
    this.update(this.ready);
    this.view.render({phase:this.phase,mode:this.mode,host:this.roster[0]?.name??"",started:this.started,error,
      people:this.roster.map(person=>{
        const self=person.id===this.self;
        const peer=this.peers.get(person.id);
        return {...person,self,stream:self?this.stream:peer?.stream,connected:self||peer?.pc.connectionState==="connected",
          muted:self?this.muted:person.muted,cameraOff:self?this.cameraOff:person.cameraOff};
      }),
    });
  }

  private drop(id:string,p:Peer){
    this.peers.delete(id);
    clearTimeout(p.retry);
    p.pc.close();
    p.audio.pause();
    p.audio.srcObject=null;
    for(const t of p.stream.getTracks())t.stop();
  }

  private exitFullscreen(){
    if(this.ownsFullscreen&&document.fullscreenElement)void document.exitFullscreen().catch(()=>{});
    this.ownsFullscreen=false;
  }

  private release(){
    ++this.attempt;
    clearTimeout(this.timer);
    this.exitFullscreen();
    for(const t of this.stream?.getTracks()??[]){t.onended=null;t.stop();}
    this.stream=undefined;
    for(const [id,p] of this.peers)this.drop(id,p);
    this.audioUnlock.hidden=true;
    this.started=0;
  }

  private reset(){
    this.release();
    this.pair="";
    this.roster=[];
    this.phase="idle";
    this.render();
  }

  private leave(key?:CallTextKey){
    if(this.stream)this.emit({kind:"leave"});
    if(this.roster.some(p=>p.id!==this.self)){
      this.release();
      this.roster=this.roster.filter(p=>p.id!==this.self);
      this.phase="available";
      this.render();
    }else this.reset();
    if(key)this.error(key);
  }

  private error(key:CallTextKey){
    const text=callText(this.locale,key);
    this.report(text);
    if(this.phase!=="idle")this.render(text);
  }

  disconnect(){
    this.ready=false;
    this.reset();
  }

  destroy(){
    this.destroyed=true;
    this.release();
    this.view.destroy();
    this.audioUnlock.remove();
  }
}
