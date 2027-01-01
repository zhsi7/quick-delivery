import { animate } from "motion";
import QRCode from "qrcode";
import copy from "../content.json";
import { DirectTransfer, type Signal } from "./direct";
import "./style.css";
import { Calls } from "./calls";
import { Conference, type ConferenceEvent } from "./conference";

type Locale = keyof typeof copy;
type Label = keyof typeof copy.en;
type Member = {id:string;name:string;online:boolean};
type ChatMessage = {from:string;name:string;to:string;text:string;at:string};
type FileInfo = {id:string;name:string;size:number;from:string;to:string;expires:string;at:string;fromName:string};
type RelayStorage = {used:number;remaining:number;limit:number;fileLimit:number};
type Room = {iceServers?:RTCIceServer[];relayStorage?:RelayStorage;id:string;member:string;owner:string;creator:string;code:string;direct:boolean;expires:string;now:string;members:Member[];contacts:Record<string,string>;chatRevision:number;messages:ChatMessage[];files:FileInfo[]};

const languageNames: Record<Locale,string> = {zh:"中文",en:"English",fr:"Français",ru:"Русский",ja:"日本語"};
const accentNames = ["graphite", "copper", "olive", "brick", "amber", "berry"] as const;
const backgroundNames = ["neutral", "stone", "sand", "sage", "clay", "rose"] as const;
const storage = {
 get(key:string) {try{return localStorage.getItem(key);}catch{return null;}},
 set(key:string,value:string) {try{localStorage.setItem(key,value);}catch{/* preference is optional */}},
 remove(key:string) {try{localStorage.removeItem(key);}catch{/* preference is optional */}},
};
const pathLang = location.pathname.split("/")[1];
const localizedPath=(lang:string)=>"/"+lang+"/"+location.search+location.hash;
const manual=storage.get("qd-language");
const detected=navigator.languages.map((v)=>v.split("-")[0]).find((v)=>Object.hasOwn(copy,v));
let locale=(Object.hasOwn(copy,pathLang) ? pathLang : manual || document.documentElement.lang || detected || "fr") as Locale;
if (!Object.hasOwn(copy,locale)) locale="fr";
function saveLocale(choice:string) {
 storage.set("qd-language",choice);
 document.cookie="qd_language="+encodeURIComponent(choice)+"; Path=/; Max-Age=31536000; SameSite=Lax"+(location.protocol==="https:"?"; Secure":"");
}
if (!manual && Object.hasOwn(copy,pathLang)) {
 document.cookie="qd_language="+encodeURIComponent(locale)+"; Path=/; SameSite=Lax"+(location.protocol==="https:"?"; Secure":"");
}
if (manual && Object.hasOwn(copy,manual) && Object.hasOwn(copy,pathLang) && manual!==pathLang) {
 location.replace(localizedPath(manual));
}
const t=(key:string)=>copy[locale][key as Label] ?? copy.en[key as Label] ?? key;
const sizeText=(n:number) => new Intl.NumberFormat(locale,{maximumFractionDigits:1}).format(n/(n>=1e9?1e9:n>=1e6?1e6:n>=1000?1000:1))+" "+(n>=1e9?"GB":n>=1e6?"MB":n>=1000?"KB":"B");
let theme=storage.get("qd-theme") ?? "system";
function savedSwatch(key: string, names: readonly string[]) {
 const value = storage.get(key) ?? "0";
 return names.some((_, index) => String(index) === value) ? value : "0";
}
let color = savedSwatch("qd-color", accentNames);
let background = savedSwatch("qd-background", backgroundNames);
const dark=matchMedia("(prefers-color-scheme: dark)");
const reduced=matchMedia("(prefers-reduced-motion: reduce)");
const setTheme=()=>{
 document.documentElement.dataset.theme=theme==="system"?(dark.matches?"dark":"light"):theme;
 document.documentElement.dataset.palette=color;
 document.documentElement.dataset.background=background;
};
setTheme();dark.addEventListener("change",setTheme);
function element<K extends keyof HTMLElementTagNameMap>(tag:K,className="",text?:string):HTMLElementTagNameMap[K] {
 const node=document.createElement(tag);
 if(className)node.className=className;
 if(text!==undefined)node.textContent=text;
 return node;
}
function button(text:string, style="button secondary", action?:()=>void) {
 const b=element("button",style,text);b.type="button";if(action)b.addEventListener("click",action);return b;
}
function input(label:string,name:string,type="text") {
 const field=element("input","input");field.name=name;field.type=type;field.placeholder=label;field.required=true;
 field.setAttribute("aria-label",label);return field;
}
function labeled(label:string,field:HTMLElement) {
 const node=element("label","field");node.append(element("span","field-label",label),field);return node;
}
function select(values:Record<string,string>,value:string,label:string,changed:(v:string)=>void){
 const control=element("select","input compact");control.setAttribute("aria-label",label);
 for(const [v,text] of Object.entries(values)){const opt=element("option","",text);opt.value=v;control.append(opt);}
 control.value=value;control.addEventListener("change",()=>changed(control.value));return control;
}
function swatches(kind: "palette" | "background", title: Label, names: readonly Label[], value: string, changed: (value: string) => void) {
 const group = element("fieldset", "swatch-group");
 const choices = element("div", "swatches");
 names.forEach((name, index) => {
  const swatch = element("label", "swatch");
  const radio = element("input");
  const chip = element("span", "swatch-chip");
  const label = t(name);
  radio.type = "radio";
  radio.name = kind;
  radio.value = String(index);
  radio.checked = radio.value === value;
  radio.setAttribute("aria-label", label);
  chip.setAttribute("aria-hidden", "true");
  swatch.dataset[kind] = radio.value;
  swatch.title = label;
  radio.addEventListener("change", () => changed(radio.value));
  swatch.append(radio, chip);
  choices.append(swatch);
 });
 group.append(element("legend", "field-label", t(title)), choices);
 return group;
}
function preferences() {
 const shell = document.querySelector("#preferences");
 if (!shell) return;

 const localePicker=select({"":t("auto"),...languageNames},manual??"",t("lang"),(choice)=>{
  const selected=choice||detected||"fr";
  saveLocale(choice);
  if (location.pathname==="/"||Object.hasOwn(copy,pathLang)) location.href=localizedPath(selected);
  else location.reload();
 });
 const themePicker=select({system:t("system"),light:t("light"),dark:t("dark")},theme,t("theme"),(value)=>{
  theme = value;
  storage.set("qd-theme", value);
  setTheme();
 });
 const accentPicker = swatches("palette", "accentPalette", accentNames, color, (value) => {
  color = value;
  storage.set("qd-color", value);
  setTheme();
 });
 const backgroundPicker = swatches("background", "backgroundPalette", backgroundNames, background, (value) => {
  background = value;
  storage.set("qd-background", value);
  setTheme();
 });
 shell.replaceChildren(labeled(t("lang"), localePicker), labeled(t("theme"), themePicker), accentPicker, backgroundPicker);
}
preferences();
const banner=document.querySelector<HTMLElement>("#banner")!;
const siteStatusChanged=new EventTarget();
type SiteStatus={full:boolean;capacityFull:boolean;paused:boolean;directEnabled:boolean;limit:number;trafficReduced:boolean;trafficExhausted:boolean;trafficResetAt:string;trafficReduceAt:number;trafficRoomLimit:number;trafficLedgerPaused:boolean};
let siteStatus:SiteStatus|undefined;
let statusRequest=0;
function writeBlock(direct=false){
 if(siteStatus?.trafficExhausted)return "trafficExhausted";
 return siteStatus?.capacityFull?"siteCapacityFull":direct&&siteStatus?.directEnabled===false?"directDisabled":"";
}
async function globalStatus(){
 const request=++statusRequest;
 try{
  const next=await api<SiteStatus>("/api/status");
  if(request!==statusRequest)return;
  const previous=siteStatus;
  siteStatus=next;
  const reset=new Intl.DateTimeFormat(locale,{dateStyle:"medium",timeStyle:"short",timeZone:"Asia/Shanghai"}).format(new Date(next.trafficResetAt));
  const text=next.trafficExhausted?t("trafficExhausted").replace("{reset}",reset):
   next.capacityFull?t("siteCapacityFull"):next.trafficLedgerPaused?t("trafficLedgerUnavailable"):next.full?t("full"):next.paused?t("uploadPaused"):
   next.trafficReduced?t("trafficReduced").replace("{percent}",new Intl.NumberFormat(locale).format(next.trafficReduceAt))
    .replace("{file}",sizeText(next.limit)).replace("{room}",sizeText(next.trafficRoomLimit)):"";
  if(banner.textContent!==text)banner.textContent=text;
  banner.hidden=!text;
  banner.dataset.capacityFull=String(next.capacityFull||next.trafficExhausted);
  if(!previous||next.capacityFull!==previous.capacityFull||next.directEnabled!==previous.directEnabled||next.limit!==previous.limit||next.trafficExhausted!==previous.trafficExhausted)
   siteStatusChanged.dispatchEvent(new Event("change"));
 }catch{/* keep the previous status */}
}
void globalStatus();
setInterval(()=>{if(!document.hidden)void globalStatus();},12_000);
document.addEventListener("visibilitychange",()=>{if(!document.hidden)void globalStatus();});
window.addEventListener("pageshow",event=>{if(event.persisted)void globalStatus();});

class ApiError extends Error {
 constructor(public code:string,public status:number=0){super(code);}
}
async function api<T=unknown>(path:string,method="GET",body?:unknown):Promise<T>{
 const headers=new Headers();
 if(body!==undefined)headers.set("Content-Type","application/json");
 const res=await fetch(path,{method,cache:"no-store",headers,body:body===undefined?undefined:JSON.stringify(body)});
 const value=await res.json().catch(()=>({code:"unavailable"}));
 if(!res.ok){
  if(value.code==="siteCapacityFull"||value.code==="directDisabled"||value.code==="trafficExhausted"||value.code==="trafficLedgerUnavailable")void globalStatus();
  throw new ApiError(value.code??"unavailable",res.status);
 }
 return value as T;
}
function errorText(e:unknown){return t(e instanceof ApiError?e.code==="trafficExhausted"?"trafficClosed":e.code:"unavailable");}
function reveal(target:HTMLElement){
 if (!reduced.matches) animate(target,{opacity:[0,1],transform:["translateY(7px)","translateY(0)"]},{duration:.24});
}
function note(text="",kind=""){
 const p=element("p","notice "+kind,text);p.setAttribute("role","status");return p;
}
const copyFeedback=new WeakMap<HTMLElement,{label:string;timer:number}>();
function copyText(value:string,target:HTMLElement){
 navigator.clipboard?.writeText(value).then(()=>{
  const previous=copyFeedback.get(target);
  if(previous)clearTimeout(previous.timer);
  const label=previous?.label??target.textContent??"";
  target.textContent=t("copied");
  const timer=window.setTimeout(()=>{
   target.textContent=label;
   copyFeedback.delete(target);
  },1600);
  copyFeedback.set(target,{label,timer});
 }).catch(()=>undefined);
}
function safeLink(value:string){
 try{const u=new URL(value);if(!u.username&&!u.password&&(u.protocol==="https:"||u.protocol==="http:"))return u.href;}catch{/* plain text */}return null;
}
function downloadBlob(blob:Blob,name:string){
 const link=element("a");link.href=URL.createObjectURL(blob);link.download=name;
 link.click();setTimeout(()=>URL.revokeObjectURL(link.href),60000);
}
const wait=(ms:number,signal?:AbortSignal)=>new Promise<void>((resolve,reject)=>{
 if(signal?.aborted){reject(new DOMException("Aborted","AbortError"));return;}
 const onAbort=()=>{clearTimeout(timer);reject(new DOMException("Aborted","AbortError"));};
 const timer=window.setTimeout(()=>{signal?.removeEventListener("abort",onAbort);resolve();},ms);
 signal?.addEventListener("abort",onAbort,{once:true});
});
function roomPath(room: {id:string;direct:boolean}) {
 return (room.direct?"/direct/":"/room/")+encodeURIComponent(room.id);
}
function remainingTime(expires:string,now=Date.now()) {
 const seconds=Math.max(0,Math.ceil((Date.parse(expires)-now)/1000));
 const parts=[Math.floor(seconds%3600/60),seconds%60];
 if(seconds>=3600)parts.unshift(Math.floor(seconds/3600));
 return parts.map(n=>String(n).padStart(2,"0")).join(":");
}
type RoomTarget={id:string;direct:boolean};
type RoomSummary=RoomTarget&{created:boolean;expires:string;joined:string};
type RoomHistory={rooms:RoomSummary[];otherOrigin:string;now:string};
async function resumeSavedRoom(id:string){
 const endpoint="/api/rooms/"+encodeURIComponent(id)+"/resume";
 const current=await api<RoomTarget>(endpoint,"POST");
 location.assign(roomPath(current));
}
storage.remove("qd-last-room-password");
storage.remove("qd-opted-in-room-password");
storage.remove("qd-remember-room-password");
function inviteCodeField(initial:string){
 const code=input(t("code"),"code");
 const compact=(s:string)=>s.replace(/[-\s]/g,"");
 code.classList.add("invite-input");
 code.autocomplete="off";
 code.autocapitalize="none";
 code.setAttribute("autocorrect","off");
 code.spellcheck=false;
 code.enterKeyHint="next";
 code.placeholder="aB7k9X";
 code.minLength=code.maxLength=6;
 code.pattern="(?=.*[A-Za-z])(?=.*[0-9])[A-Za-z0-9]{6}";
 code.value=compact(initial);
 const validate=()=>code.setCustomValidity(code.value&&!/^(?=.*[A-Za-z])(?=.*[0-9])[A-Za-z0-9]{6}$/.test(code.value)?t("invalidInviteCode"):"");
 code.oninput=validate;
 code.onpaste=event=>{
  const text=event.clipboardData?.getData("text/plain");
  if(!text)return;
  event.preventDefault();
  const pasted=compact(text);
  // Never truncate an old or malformed invitation to a different six-character code.
  const from=code.selectionStart??0,to=code.selectionEnd??from;
  const value=pasted.length>=6?pasted:code.value.slice(0,from)+pasted+code.value.slice(to);
  code.value=value.length>6?"":value;
  validate();
  if(value.length>6){
   code.setCustomValidity(t("invalidInviteCode"));
   code.reportValidity();
  }
 };
 validate();
 return code;
}

function roomPasswordField(joining:boolean,value:string){
 const password=input(t("roomPassword"),"room-password","password");
 password.id="room-password";
 password.minLength=8;
 password.maxLength=1024;
 password.autocomplete="off";
 password.autocapitalize="none";
 password.spellcheck=false;
 password.value=value;
 password.setAttribute("autocorrect","off");
 const validatePassword=()=>{
  const value=password.value;
  const invalid=Array.from(value).length<8||!value.trim()||new TextEncoder().encode(value).length>1024;
  password.setCustomValidity(value&&invalid?t("roomPasswordLength"):"");
 };
 password.addEventListener("input",validatePassword);
 validatePassword();
 const field=element("div","field");
 const label=element("label","field-label",t("roomPassword"));
 label.htmlFor=password.id;
 const hint=element("small","muted",t(joining?"roomPasswordJoinHelp":"roomPasswordCreateHelp"));
 hint.id="room-password-help";
 password.setAttribute("aria-describedby",hint.id);
 const controls=element("div","room-password-controls");
 const visibility=button(t("showRoomPassword"));
 visibility.setAttribute("aria-controls",password.id);
 visibility.onclick=()=>{
  const show=password.type==="password";
  password.type=show?"text":"password";
  visibility.textContent=t(show?"hideRoomPassword":"showRoomPassword");
 };
 controls.append(password,visibility);
 field.append(label,controls,hint);
 return {password,field};
}

function durationField(initial:string,changed:(value:string)=>void){
 const field=element("div","field duration-field");
 const label=element("label","field-label",t("durationLabel"));
 const minutes=element("input","input");
 minutes.id="room-duration";
 minutes.name="durationMinutes";
 minutes.type="number";minutes.inputMode="numeric";minutes.autocomplete="off";
 minutes.min="1";minutes.max="60";minutes.step="1";minutes.required=true;
 minutes.value=initial;
 label.htmlFor=minutes.id;
 const hint=element("small","muted",t("durationHint"));hint.id="duration-hint";
 const error=element("small","error",t("invalidRoomDuration"));error.id="duration-error";
 const controls=element("div","duration-controls");
 const presets=[10,30,60];
 const shortcuts=presets.map(n=>{
  const label=t("minutePreset").replace("{n}",String(n));
  const preset=button("","button secondary");
  preset.setAttribute("aria-label",label);
  preset.append(String(n),element("span","preset-unit",label.slice(String(n).length).trim()));
  preset.onclick=()=>{minutes.value=String(n);update(false);};
  return preset;
 });
 function update(validate:boolean){
  const invalid=validate&&!minutes.validity.valid;
  minutes.setAttribute("aria-invalid",String(invalid));
  minutes.setAttribute("aria-describedby",invalid?hint.id+" "+error.id:hint.id);
  error.hidden=!invalid;
  shortcuts.forEach((b,index)=>b.setAttribute("aria-pressed",String(minutes.valueAsNumber===presets[index])));
  changed(minutes.value);
 }
 minutes.oninvalid=()=>update(true);
 minutes.onblur=()=>update(true);
 minutes.oninput=()=>update(false);
 update(false);
 controls.append(minutes,...shortcuts);
 field.append(label,controls,hint,error);
 return {field,minutes};
}

function entry(){
 const slot=document.querySelector<HTMLElement>("#actions");
 const history=document.querySelector<HTMLElement>("#room-history");
 if(!slot||!history)return;
 const readInvite=()=>{
  const url=new URL(location.href);
  const params=new URLSearchParams(url.hash.slice(1));
  const value=params.get("code")??url.searchParams.get("code")??"";
  if(params.has("code")||url.searchParams.has("code")){
   url.searchParams.delete("code");url.hash="";
   window.history.replaceState(null,"",url);
  }
  return value;
 };
 let invite=readInvite();
 let mode=invite?"join":"receive";
 let creationPassword="";
 let duration="10";
 let serverOffset=0;
 let group:"created"|"joined"="created";
 let data:RoomHistory|undefined;
 let identityReady=false;
 let syncEntry=()=>{};
 siteStatusChanged.addEventListener("change",()=>syncEntry());
 let failed=false;
 const created=button(t("createdRooms"));
 const joined=button(t("recentRooms"));
 const tabs=element("div","history-tabs");
 const list=element("div","history-list");
 const historyStatus=note();
 tabs.append(created,joined);history.append(tabs,list,historyStatus);
 created.onclick=()=>{group="created";paintHistory();};
 joined.onclick=()=>{group="joined";paintHistory();};
 const populate=async()=>{
  try{
   data=await api<RoomHistory>("/api/me/rooms");
   serverOffset=Date.parse(data.now)-Date.now();
   failed=false;
  }catch{failed=true;}
  finally{
   identityReady=true;
   paintHistory();
   syncEntry();
  }
 };
 const resume=async (room:RoomSummary,button:HTMLButtonElement)=>{
  button.disabled=true;historyStatus.textContent="";
  try{
   await resumeSavedRoom(room.id);
  }catch(e){
   historyStatus.textContent=errorText(e);
   void populate();
  }finally{button.disabled=false;}
 };
 let signature="";
 function paintHistory(){
  created.setAttribute("aria-pressed",String(group==="created"));
  joined.setAttribute("aria-pressed",String(group==="joined"));
  const now=Date.now()+serverOffset;
  const rows=(data?.rooms??[]).filter(room=>room.created===(group==="created")&&Date.parse(room.expires)>now);
  const fingerprint=JSON.stringify([group,rows,failed,identityReady,data?.otherOrigin]);
  if(fingerprint!==signature){
   signature=fingerprint;
   list.replaceChildren();
   for(const room of rows){
    const row=element("div","history-row");
    const title=element("strong","",t(room.direct?"directRoom":"relayRoom"));
    const clock=element("small","muted");clock.dataset.expires=room.expires;
    const info=element("div","history-info");info.append(title,clock);
    const enter=button(t("returnRoom"),"button secondary",()=>void resume(room,enter));
    row.append(info,enter);list.append(row);
   }
   if(group==="created"&&data?.otherOrigin){
    const link=element("a","button secondary",t("roomOtherSite"));link.href=data.otherOrigin;
    list.append(link);
   }else if(!rows.length){
    list.append(note(t(failed?"unavailable":!identityReady?"loading":"noActiveRooms")));
   }
  }
  for(const timer of list.querySelectorAll<HTMLElement>("[data-expires]")){
   timer.textContent=t("remainingRoom").replace("{time}",remainingTime(timer.dataset.expires!,now));
  }
 }
 const make=()=>{
  const formTabs=element("div","tabs");
  for(const [id,label] of [["receive","relayRoom"],["join","join"],["directStart","directRoom"]]){
   const tab=button(t(label),mode===id?"tab current":"tab",()=>{
    const old=slot.querySelector<HTMLInputElement>('[name="name"]');
    if(old)storage.set("qd-name",old.value);
    mode=id;make();
   });
   tab.setAttribute("aria-pressed",String(mode===id));formTabs.append(tab);
  }
  const form=element("form","entry-form");
  form.method="post";form.action=mode==="join"?"/api/join":"/api/rooms";
  const name=input(t("name"),"name");name.maxLength=32;name.setAttribute("autocomplete","nickname");name.value=storage.get("qd-name")??"";
  const code=inviteCodeField(invite);
  const joining=mode==="join";
  const direct=mode==="directStart";
  const {password,field:passwordField}=roomPasswordField(joining,joining?"":creationPassword);
  if(!joining)password.oninput=()=>{creationPassword=password.value;};
  const title=element("div","entry-title");
  title.append(element("h2","",t(mode==="join"?"connect":mode==="directStart"?"newDirectRoom":"newRelayRoom")),
   element("p","muted",t(mode==="join"?"joinCodeHelp":mode==="directStart"?"directEntryHelp":"relayEntryHelp")));
  if(joining){
   title.lastElementChild!.id="invite-code-help";
   code.setAttribute("aria-describedby","invite-code-help");
  }
  const submit=button(t(mode==="join"?"connect":"create"),"button primary");submit.type="submit";
  const status=note();status.setAttribute("role","status");
  const availability=note("","error");
  syncEntry=()=>{
   const blocked=joining?"":writeBlock(direct);
   submit.disabled=!identityReady||Boolean(submit.dataset.sending)||Boolean(blocked);
   availability.textContent=blocked==="directDisabled"?t(blocked):"";
  };
  syncEntry();
  const fields=element("div","entry-fields");
  fields.append(labeled(t("name"),name));
  if(joining)fields.append(labeled(t("code"),code));
  fields.append(passwordField);
  const time=joining?undefined:durationField(duration,v=>{duration=v;});
  if(time)fields.append(time.field);
  form.append(title,fields,submit,availability,status);
  form.onsubmit=async(event)=>{
   event.preventDefault();
   if(submit.disabled)return;
   submit.dataset.sending="1";syncEntry();status.textContent="";
   try{
    storage.set("qd-name",name.value);
    const submittedPassword=password.value;
    const payload={name:name.value,password:submittedPassword};
    const result=await api<RoomTarget>(joining?"/api/join":"/api/rooms","POST",joining?{...payload,code:code.value}:{...payload,direct,durationMinutes:Number(duration)});
    password.value="";creationPassword="";code.value="";
    location.assign(roomPath(result));
   }catch(e){
    status.textContent=errorText(e);status.className="notice error";
    if(e instanceof ApiError&&e.code==="roomAccessDenied"&&password.isConnected){password.focus();password.select();}
    if(e instanceof ApiError&&e.code==="oneRoomOnly"){group="created";void populate();history.scrollIntoView({block:"nearest"});}
   }finally{delete submit.dataset.sending;syncEntry();}
  };
  slot.replaceChildren(formTabs,form);reveal(form);
 };
 make();paintHistory();
 window.addEventListener("hashchange",()=>{
  const code=readInvite();
  if(!code||code===invite)return;
  const currentName=slot.querySelector<HTMLInputElement>('[name="name"]');
  if(currentName)storage.set("qd-name",currentName.value);
  invite=code;
  mode="join";
  make();
 });
 void populate();
 setInterval(paintHistory,1000);
 setInterval(()=>{if(!document.hidden)void populate();},12_000);
 document.addEventListener("visibilitychange",()=>{if(!document.hidden)void populate();});
}

type DirectState="waiting"|"checking"|"ready"|"unavailable";
class RoomPage {
 private room?:Room;
 private socket?:WebSocket;
 private socketTimer?:number;
 private readonly status=note();
 private readonly progress=element("div","transfers");
 private readonly members=element("div","conversation-list");
 private readonly invite=element("div","invite");
 private readonly remaining=element("p","notice");
 private readonly ownerBadge=element("span","pill");
 private activePreview?:HTMLDialogElement;
 private readonly chatDialog=element("dialog","in-call-chat");
 private readonly chatPanel=element("div","chat-panel");
 private calls?:Calls;
 private conference?:Conference;
 private readonly roomActions=element("div","room-toolbar-actions");
 private readonly callActions=element("div","call-actions");
 private readonly peerState=element("p","connection-message");
 private readonly recipientTitle=element("h2");
 private readonly relayPolicy=element("div","relay-quota");
 private readonly quotaMeter=element("meter","relay-quota-meter");
 private readonly quotaUsage=element("strong","relay-quota-usage",t("loading"));
 private readonly quotaRemaining=element("span","muted");
 private readonly quotaFile=element("span","muted");
 private readonly quotaFull=element("small","relay-quota-full",t("relayQuotaFull"));
 private readonly closeRoom=button(t("closeRoom"),"button danger");
 private readonly shared=element("dialog","room-details");
 private readonly detailsButton=button(t("roomDetails"),"button secondary");
 private readonly inviteButton=button(t("showInvite"),"button primary");
 private readonly drawerMembers=element("ul","drawer-members");
 private readonly drawerRemaining=element("span","drawer-remaining");
 private readonly drawerRoomCount=element("span","muted");
 private readonly attach=button(t("attachFile"));
 private readonly inputFile=element("input","standard-file-input");
 private readonly send=button(t("send"),"button primary");
 private readonly draft=element("textarea","input chat-draft");
 private readonly attachments=element("div","attachment-drafts");
 private readonly messages=element("div","message-list");
 private readonly peers=new Map<string,DirectTransfer>();
 private readonly signaling=new Map<string,Promise<void>>();
 private staged:File[]=[];
 private readonly drafts=new Map<string,{text:string;files:File[]}>();
 private recipient="";
 private onlinePeer="";
 private directState:DirectState="waiting";
 private probeID="";
 private probeTarget="";
 private probeTimer?:number;
 private probePending=false;
 private nextProbe=0;
 private roomClosed=false;
 private serverOffset=0;
 private deadlineTimer?:number;
 private pollTimer?:number;
 private ticker?:number;
 private roomEndReason="expired";
 private polling=false;
 private refreshAgain=false;
 private inviteCode="";
 private maskInvitePassword?:()=>void;
 private drawerSnapshot="";
 private sending=false;
 private relayLimit=40_000_000;
 private messageSnapshot="";
 private memberSnapshot="";

 constructor(private id:string,private root:HTMLElement,private direct:boolean){
  this.root.classList.add(direct?"direct-workspace":"chat-workspace");
  const title=element("h1","",t(direct?"directRoom":"relayRoom"));
  const heading=element("div","room-heading");
  const titleRow=element("div","room-title-row");
  this.ownerBadge.hidden=true;
  titleRow.append(title,this.ownerBadge);
  heading.append(titleRow,this.remaining);
  const leave=button(t("leave"),"button secondary",()=>void this.leave());
  this.closeRoom.hidden=true;
  this.closeRoom.onclick=()=>void this.close();
  const actions=element("div","room-detail-actions");
  actions.append(leave,this.closeRoom);
  this.shared.id="room-details";
  document.addEventListener("visibilitychange",()=>{if(document.hidden)this.maskInvitePassword?.();});
  this.shared.addEventListener("close",()=>this.maskInvitePassword?.());
  this.shared.setAttribute("aria-labelledby","drawer-title");
  this.detailsButton.setAttribute("aria-haspopup","dialog");
  this.inviteButton.setAttribute("aria-haspopup","dialog");
  this.detailsButton.setAttribute("aria-controls",this.shared.id);
  this.inviteButton.setAttribute("aria-controls",this.shared.id);
  this.inviteButton.hidden=true;
  this.detailsButton.onclick=()=>this.openDetails();
  this.inviteButton.onclick=()=>this.openDetails();
  const drawerTitle=element("h2","",t("roomDetails"));
  drawerTitle.id="drawer-title";
  const closeDrawer=button(t("closePreview"),"button secondary",()=>this.shared.close());
  closeDrawer.autofocus=true;
  const header=element("div","drawer-header");
  header.append(drawerTitle,closeDrawer);
  const stats=element("div","drawer-stats");
  stats.append(element("strong","",t(direct?"directRoom":"relayRoom")),this.drawerRemaining);
  const people=element("section","drawer-people");
  const peopleHeading=element("div","drawer-people-heading");
  peopleHeading.append(element("h3","",t("people")),this.drawerRoomCount);
  people.append(peopleHeading,this.drawerMembers);
  this.shared.append(header,stats,this.invite,people,actions);
  this.shared.addEventListener("click",event=>{
   if(event.target!==this.shared)return;
   const rect=this.shared.getBoundingClientRect();
   if(event.clientX<rect.left||event.clientX>rect.right||event.clientY<rect.top||event.clientY>rect.bottom)this.shared.close();
  });
  const top=element("div","workspace-title room-toolbar");
  const topActions=this.roomActions;
  topActions.append(this.detailsButton,this.inviteButton);
  top.append(heading,topActions);
  this.root.append(top,this.shared);
  this.inputFile.type="file";
  this.inputFile.multiple=true;
  this.inputFile.hidden=true;
  this.attach.onclick=()=>this.inputFile.click();
  if(direct)this.buildDirect();
  else this.buildChat();
  const sync=()=>{
   if(this.roomClosed)return;
   if(siteStatus?.trafficExhausted){
    for(const transfer of this.peers.values())transfer.stop("cancelled",true);
    this.peers.clear();this.signaling.clear();
    if(!this.roomClosed)void this.refresh();
   }
   if(direct){
    this.relayLimit=siteStatus?.limit??this.relayLimit;
    if(writeBlock(true)){
     this.stopProbe();
     this.directState="waiting";
     this.nextProbe=0;
    }else this.checkDirect();
   }
   this.updateControls();
  };
  window.addEventListener("pageshow",event=>{if(event.persisted)location.reload();});
  siteStatusChanged.addEventListener("change",sync);
  sync();
  void this.refresh().then(()=>{if(this.room)this.connect();});
  this.pollTimer=window.setInterval(()=>void this.refresh(),2500);
  this.ticker=window.setInterval(()=>this.countdown(),1000);
 }

 private openDetails(){
  if(!this.shared.open)this.shared.showModal();
 }

 private chatButton(){
  const label={en:"Chat",zh:"聊天",fr:"Chat",ru:"Чат",ja:"チャット"}[locale];
  const trigger=button(label,"open-call-chat",()=>{
   if(this.roomClosed||this.chatDialog.open)return;
   this.chatDialog.append(this.chatPanel);
   this.chatDialog.showModal();
   this.messages.scrollTop=this.messages.scrollHeight;
   if(!this.draft.disabled)this.draft.focus({preventScroll:true});
  });
  trigger.setAttribute("aria-haspopup","dialog");
  return trigger;
 }
 private buildChat(){
  const compose=element("form","chat-composer");
  this.draft.rows=4;
  this.draft.maxLength=8192;
  this.draft.name="text";
  this.draft.placeholder=t("message");
  this.draft.setAttribute("aria-label",t("message"));
  this.draft.oninput=()=>this.updateControls();
  this.draft.addEventListener("keydown",event=>{
   if(event.key!=="Enter"||event.shiftKey||event.isComposing||event.keyCode===229)return;
   event.preventDefault();
   if(!this.send.disabled)compose.requestSubmit();
  });
  this.draft.addEventListener("paste",event=>{
   const files=Array.from(event.clipboardData?.files??[]);
   if(files.length){event.preventDefault();this.stageFiles(files);}
  });
  this.send.type="submit";
  const row=element("div","composer-row");
  this.attach.classList.add("compose-attach");
  const svg=document.createElementNS("http://www.w3.org/2000/svg","svg");
  svg.setAttribute("viewBox","0 0 24 24");
  svg.setAttribute("aria-hidden","true");
  svg.setAttribute("fill","none");
  svg.setAttribute("stroke","currentColor");
  svg.setAttribute("stroke-width","1.8");
  svg.setAttribute("stroke-linecap","round");
  const clip=document.createElementNS(svg.namespaceURI,"path");
  clip.setAttribute("d","M8 13.5l6.9-6.9a2 2 0 0 1 2.8 2.8l-7.9 7.9a4 4 0 0 1-5.7-5.7l8.4-8.4");
  svg.append(clip);
  this.attach.replaceChildren(svg);
  this.attach.setAttribute("aria-label",t("attachFile"));
  this.attach.title=t("attachFile");
  row.append(this.attach,this.send,this.inputFile);
  compose.append(this.draft,this.attachments,row);
  compose.onsubmit=event=>{event.preventDefault();void this.sendMessage();};
  this.inputFile.onchange=()=>{
   this.stageFiles(Array.from(this.inputFile.files??[]));
   this.inputFile.value="";
  };
  const side=element("aside","chat-sidebar");
  side.append(element("h2","",t("conversations")),this.members);
  const header=element("div","conversation-heading");
  const name=element("div");name.append(this.recipientTitle,this.peerState);
  this.buildRelayQuota();
  header.append(name,this.callActions,this.relayPolicy);
  this.peerState.className="muted";
  this.messages.setAttribute("role","log");
  this.messages.setAttribute("aria-label",t("chatTitle"));
  this.messages.tabIndex=0;
  const body=element("section","conversation");
  body.append(header,this.messages,this.progress,this.status,compose);
  body.ondragover=event=>{if(event.dataTransfer?.types.includes("Files"))event.preventDefault();};
  body.ondrop=event=>{
   if(!event.dataTransfer?.files.length)return;
   event.preventDefault();
   this.stageFiles(Array.from(event.dataTransfer.files));
  };
  this.chatPanel.append(side,body);
  const close=button(t("closePreview"),"button secondary",()=>this.chatDialog.close());
  const bar=element("div","drawer-header");
  const title=element("h2","",t("chatTitle"));
  title.id="in-call-title";
  bar.append(title,close);
  this.chatDialog.setAttribute("aria-labelledby",title.id);
  this.chatDialog.append(bar);
  this.chatDialog.onclose=()=>{
   if(!this.roomClosed)this.root.append(this.chatPanel);
  };
  this.root.append(this.chatPanel,this.chatDialog);
 }

 private buildRelayQuota(){
  const summary=element("div","relay-quota-summary");
  const label=element("span","relay-quota-label",t("relayQuotaLabel"));
  label.id="relay-quota-label";
  summary.append(label,this.quotaUsage);
  this.quotaMeter.setAttribute("aria-labelledby",label.id);
  this.quotaMeter.hidden=true;
  this.quotaFull.hidden=true;
  const limits=element("div","relay-quota-limits");
  limits.append(this.quotaRemaining,this.quotaFile);
  this.relayPolicy.append(summary,this.quotaMeter,limits,this.quotaFull);
 }

 private renderRelayQuota(usage:RelayStorage){
  this.relayLimit=usage.fileLimit;
  const amount=t("relayQuotaUsage").replace("{used}",sizeText(usage.used)).replace("{limit}",sizeText(usage.limit));
  this.quotaUsage.textContent=amount;
  this.quotaMeter.max=usage.limit;
  this.quotaMeter.value=Math.min(usage.used,usage.limit);
  this.quotaMeter.hidden=false;
  const full=usage.used>=usage.limit;
  this.relayPolicy.dataset.state=full?"full":usage.used>=usage.limit*.85?"near":"normal";
  this.quotaFull.hidden=!full;
  const remaining=t("relayRoomRemaining").replace("{remaining}",sizeText(usage.remaining));
  this.quotaRemaining.textContent=remaining;
  this.quotaMeter.setAttribute("aria-valuetext",`${amount} · ${remaining}`);
  this.quotaFile.textContent=t("relayLimitLabel").replace("{limit}",sizeText(usage.fileLimit));
 }

 private buildDirect(){
  this.peerState.setAttribute("role","status");
  const panel=element("section","panel direct-panel");
  const connection=element("div","direct-connection");
  const linkStatus=element("div","direct-status-card");
  linkStatus.append(element("h2","",t("connectionStatus")),this.peerState);
  const linked=element("div","direct-peer-card");
  linked.append(this.recipientTitle,this.members);
  connection.append(linkStatus,linked);
  this.attach.textContent=t("selectFiles");
  this.attach.className="button primary";
  this.inputFile.onchange=()=>{
   const files=Array.from(this.inputFile.files??[]);
   this.inputFile.value="";
   this.sendDirectFiles(files);
  };
  const transfer=element("div","direct-drop");
  transfer.append(this.attach,this.inputFile,element("p","muted",t("directDrag")));
  transfer.ondragover=event=>{if(event.dataTransfer?.types.includes("Files"))event.preventDefault();};
  transfer.ondrop=event=>{
   if(!event.dataTransfer?.files.length)return;
   event.preventDefault();
   this.sendDirectFiles(Array.from(event.dataTransfer.files));
  };
  panel.append(connection,transfer,this.status,this.progress);
  this.root.append(panel);
 }

 private error(message:string){
  this.status.className="notice error";
  this.status.textContent=message;
 }
 private countdown(){
  if(this.roomClosed){this.remaining.textContent=this.drawerRemaining.textContent=t(this.roomEndReason);return;}
  if(!this.room)return;
  const now=Date.now()+this.serverOffset;
  const left=Date.parse(this.room.expires)-now;
  if(left<=0){this.endRoom("expired");return;}
  const warning=left<=120_000;
  const remaining=t("remainingRoom").replace("{time}",remainingTime(this.room.expires,now));
  this.remaining.textContent=(warning?t("roomEnding")+" ":"")+remaining;
  this.drawerRemaining.textContent=remaining;
 }
 private endRoom(reason:string){
  if(this.roomClosed)return;
  this.roomClosed=true;
  this.roomEndReason=reason;
  clearInterval(this.pollTimer);clearInterval(this.ticker);
  clearTimeout(this.deadlineTimer);
  this.inviteCode="";
  clearTimeout(this.socketTimer);
  this.stopProbe();
  this.chatDialog.close();
  this.conference?.destroy();
  this.calls?.destroy();
  this.socket?.close();
  this.closeRoom.hidden=true;
  this.ownerBadge.hidden=true;
  this.inviteButton.hidden=true;
  this.activePreview?.close();
  this.maskInvitePassword?.();
  this.invite.replaceChildren();
  this.messages.replaceChildren();
  this.members.replaceChildren();
  this.drawerMembers.replaceChildren();
  this.drawerRoomCount.textContent="";
  this.recipientTitle.textContent=this.peerState.textContent="";
  this.messageSnapshot=this.memberSnapshot=this.drawerSnapshot="";
  this.room=undefined;
  this.shared.close();this.detailsButton.hidden=true;
  this.relayPolicy.hidden=true;
  for(const transfer of this.peers.values())transfer.stop("cancelled",true);
  this.peers.clear();this.signaling.clear();this.drafts.clear();this.staged=[];
  this.draft.value="";
  this.renderStaged();
  this.progress.replaceChildren();
  this.updateControls();
  const end=element("div","room-ended");
  end.setAttribute("role","status");
  const back=element("a","button primary",t("backToStart"));back.href="/"+locale+"/";
  end.append(element("h1","",t(reason==="expired"?"roomEnded":reason)),back);
  this.root.replaceChildren(end);
 }
 private async refresh(){
  if(this.roomClosed)return;
  if(this.polling){this.refreshAgain=true;return;}
  this.polling=true;
  try{
   const revision=this.room?.chatRevision;
   const suffix=revision===undefined||this.direct?"":"?chatRevision="+revision;
   const next=await api<Omit<Room,"messages">&{messages?:ChatMessage[]}>("/api/rooms/"+this.id+suffix);
   if(this.roomClosed)return;
   this.serverOffset=Date.parse(next.now)-Date.now();
   const left=Date.parse(next.expires)-Date.parse(next.now);
   if(!(left>0)){this.endRoom("expired");return;}
   clearTimeout(this.deadlineTimer);
   this.deadlineTimer=window.setTimeout(()=>this.endRoom("expired"),left);
   if(next.direct!==this.direct){location.replace(roomPath(next));return;}
   this.room={...next,messages:next.messages??this.room?.messages??[]};
   if(!this.direct&&!this.calls){
    const signal=(data:object)=>{
     if(this.socket?.readyState!==WebSocket.OPEN)return false;
     this.socket.send(JSON.stringify(data));
     return true;
    };
    const servers=next.iceServers??[];
    const calls=new Calls(locale,signal,servers,()=>this.conference?.busy??false,this.chatButton());
    this.calls=calls;
    this.conference=new Conference(locale,next.member,servers,signal,()=>calls.busy,text=>this.error(text),this.chatButton());
    this.roomActions.prepend(this.conference.controls);
    this.callActions.append(calls.controls);
    window.addEventListener("pagehide",()=>{this.conference?.disconnect();this.socket?.close();},{once:true});
   }
   if(next.relayStorage)this.renderRelayQuota(next.relayStorage);
   this.render();
  }catch(e){
   if(this.roomClosed)return;
   if(e instanceof ApiError&&(e.status===404||e.status===403||e.code==="trafficExhausted")){
    this.endRoom(e.code==="trafficExhausted"?"trafficClosed":e.code);
    return;
   }
   this.error(errorText(e));
   this.updateControls();
   this.countdown();
  }finally{
   this.polling=false;
   if(this.refreshAgain){this.refreshAgain=false;void this.refresh();}
  }
 }
 private render(){
  const room=this.room!;
  this.closeRoom.hidden=room.owner!==room.member;
  this.ownerBadge.hidden=this.closeRoom.hidden;
  this.ownerBadge.textContent=t(room.owner===room.creator?"owner":"actingOwner");
  const online=room.members.filter(m=>m.id!==room.member);
  const names=new Map(online.map(m=>[m.id,m]));
  if(!this.direct){
   for(const [id,name] of Object.entries(room.contacts)){
    if(!names.has(id))names.set(id,{id,name,online:false});
   }
  }
  const members=[...names.values()].sort((a,b)=>Number(b.online)-Number(a.online)||a.name.localeCompare(b.name,locale)||a.id.localeCompare(b.id));
  // Keep the current conversation while a participant goes offline, if its history still exists.
  if(!names.has(this.recipient))this.changeRecipient((online[0]??members[0])?.id??"");
  this.onlinePeer=online.find(m=>m.id===this.recipient)?.id??"";
  const snapshot=JSON.stringify([members,this.recipient,room.owner,room.creator]);
  if(this.memberSnapshot!==snapshot){
   this.memberSnapshot=snapshot;
   this.members.replaceChildren();
   for(const m of members){
    const label=element("div","conversation-name");
    label.append(element("strong","truncate",m.name),element("small","muted",m.id===room.owner?t(m.id===room.creator?"owner":"actingOwner"):t(m.online?"chatOnline":"chatOffline")));
    const avatar=element("span","avatar",Array.from(m.name)[0]?.toUpperCase());
    const item=this.direct?element("div","conversation-item"):button("","conversation-item",()=>{
     this.changeRecipient(m.id);this.render();
    });
    if(!this.direct)item.setAttribute("aria-pressed",String(this.recipient===m.id));
    item.append(avatar,label);this.members.append(item);
   }
   if(!members.length)this.members.append(note(t("waiting")));
  }
  const selected=names.get(this.recipient);
  this.calls?.update(selected,this.socket?.readyState===WebSocket.OPEN);
  this.conference?.update(this.socket?.readyState===WebSocket.OPEN);
  this.recipientTitle.textContent=this.direct?t("peerDevice"):selected?.name??t("choosePeer");
  if(!this.direct)this.peerState.textContent=t(!selected?"chooseConversation":selected.online?"chatOnline":"chatOffline");
  this.renderRoomDetails(room);
  if(this.direct)this.checkDirect();
  else this.renderTimeline();
  this.countdown();
  this.updateControls();
 }
 private renderRoomDetails(room:Room){
  this.inviteButton.hidden=!room.code;
  const people=[...room.members].sort((a,b)=>Number(b.id===room.owner)-Number(a.id===room.owner)||a.name.localeCompare(b.name,locale));
  const snapshot=JSON.stringify([people,room.owner,room.creator]);
  if(snapshot!==this.drawerSnapshot){
   this.drawerSnapshot=snapshot;
   this.drawerRoomCount.textContent=people.length+" / "+(this.direct?2:6);
   this.drawerMembers.replaceChildren(...people.map(person=>{
    const row=element("li","drawer-person");
    const name=element("strong","truncate",person.name);
    row.append(element("span","avatar",Array.from(person.name)[0]?.toUpperCase()),name);
    if(person.id===room.member)row.append(element("small","muted",t("chatYou")));
    if(person.id===room.owner)row.append(element("small","muted",t(person.id===room.creator?"owner":"actingOwner")));
    return row;
   }));
  }
  if(this.inviteCode===room.code)return;
  this.inviteCode=room.code;
  this.invite.replaceChildren();
  if(!room.code)return;
  const qrBox=element("div","invite-qr");
  const code=element("code","code",room.code);
  const controls=element("div","invite-actions");
  const link=new URL("/",location.origin);
  link.hash=new URLSearchParams({code:room.code}).toString();
  const copyCode=button(t("copyInviteCode"),"button secondary",()=>copyText(room.code,copyCode));
  const copyLink=button(t("copyInviteLink"),"button primary",()=>copyText(link.href,copyLink));
  controls.append(copyCode,copyLink);
  const info=element("div","invite-info");
  info.append(element("h3","",t("showInvite")),element("p","muted",t("inviteScanHelp")),code,controls);
  this.invite.append(qrBox,info,this.buildInvitePassword());
  const qr=element("canvas");
  qr.setAttribute("role","img");
  qr.setAttribute("aria-label",t("inviteQR"));
  void QRCode.toCanvas(qr,link.href,{width:176,margin:4,errorCorrectionLevel:"M"}).then(()=>qrBox.append(qr)).catch(()=>{qrBox.hidden=true;});
 }
 private buildInvitePassword(){
  const section=element("section","drawer-password");
  const title=element("h3","",t("temporaryRoomPassword"));
  title.id="drawer-password-title";
  const row=element("div","drawer-password-row");
  const value=element("code","drawer-password-value","••••••••");
  value.id="drawer-password-value";
  value.setAttribute("aria-labelledby",title.id);
  const status=note();
  const view=button("","button secondary password-eye");
  view.setAttribute("aria-controls",value.id);
  const svg=document.createElementNS("http://www.w3.org/2000/svg","svg");
  svg.setAttribute("viewBox","0 0 24 24");
  svg.setAttribute("aria-hidden","true");
  svg.setAttribute("fill","none");
  svg.setAttribute("stroke","currentColor");
  svg.setAttribute("stroke-width","1.8");
  for(const data of ["M2 12s3.6-6 10-6 10 6 10 6-3.6 6-10 6-10-6-10-6Z","M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z","M4 4l16 16"]){
   const path=document.createElementNS(svg.namespaceURI,"path");
   path.setAttribute("d",data);
   svg.append(path);
  }
  view.append(svg);
  let shown=false,generation=0,hideTimer=0;
  const mask=()=>{
   clearTimeout(hideTimer);generation++;shown=false;value.textContent="••••••••";
   view.setAttribute("aria-label",t("showRoomPassword"));
   view.setAttribute("aria-pressed","false");
   status.textContent="";
  };
  this.maskInvitePassword=mask;
  mask();
  const load=async()=>{
   const current=generation;
   const result=await api<{password:string}>("/api/rooms/"+this.id+"/password","POST");
   if(current!==generation||!section.isConnected||!this.shared.open||this.roomClosed)throw new DOMException("Closed","AbortError");
   return result.password;
  };
  view.onclick=async()=>{
   if(shown){mask();return;}
   view.disabled=true;status.textContent="";
   try{
    value.textContent=await load();shown=true;
    hideTimer=window.setTimeout(mask,15000);
    view.setAttribute("aria-label",t("hideRoomPassword"));
    view.setAttribute("aria-pressed","true");
   }catch(error){
    if(!(error instanceof DOMException&&error.name==="AbortError"))status.textContent=errorText(error);
   }finally{view.disabled=false;}
  };
  const copy=button(t("copyRoomPassword"),"button secondary",()=>void copyPassword());
  async function copyPassword(){
   if(copy.disabled)return;
   copy.disabled=true;status.textContent="";
   const pending=load();
   // A promised clipboard item keeps the write inside the click's user activation.
   void pending.catch(()=>undefined);
   try{
    if(typeof ClipboardItem==="function"&&navigator.clipboard?.write){
     await navigator.clipboard.write([new ClipboardItem({"text/plain":pending.then(value=>new Blob([value],{type:"text/plain"}))})]);
    }else await navigator.clipboard.writeText(await pending);
    status.textContent=t("copied");
   }catch(error){
    if(!(error instanceof DOMException&&error.name==="AbortError")){
     try{await pending;status.textContent=t("passwordCopyFailed");}
     catch(requestError){if(!(requestError instanceof DOMException&&requestError.name==="AbortError"))status.textContent=errorText(requestError);}
    }
   }finally{copy.disabled=false;}
  }
  row.append(value,view,copy);
  section.append(title,row,status);
  return section;
 }
 private changeRecipient(id:string){
  if(this.recipient===id)return;
  if(!this.direct){
   if(this.recipient)this.drafts.set(this.recipient,{text:this.draft.value,files:this.staged});
   // Keep text typed while the room is empty. A draft addressed to a member
   // stays with that member, even when the selection changes automatically.
   const draft=this.drafts.get(id);
   this.draft.value=draft?.text??(this.recipient?"":this.draft.value);
   this.staged=draft?.files??[];
   this.renderStaged();
  }
  this.recipient=id;
 }
 private updateControls(){
  const blocked=writeBlock(this.direct);
  if(this.direct){
   const text={waiting:"waiting",checking:"checkingDirect",ready:"directReady",unavailable:"noDirectLarge"} as const;
   const message=this.roomClosed?t(this.roomEndReason):blocked?t(blocked==="siteCapacityFull"?"directHeldForCapacity":blocked==="trafficExhausted"?"trafficClosed":blocked):t(text[this.directState]).replace("{limit}",sizeText(this.relayLimit));
   if(this.peerState.textContent!==message)this.peerState.textContent=message;
   this.peerState.dataset.state=this.directState;
   this.attach.disabled=this.roomClosed||Boolean(blocked)||this.directState!=="ready";
   this.inputFile.disabled=this.attach.disabled;
   return;
  }
  const disabled=this.roomClosed||Boolean(blocked)||!this.onlinePeer||this.sending;
  this.attach.disabled=disabled;
  this.inputFile.disabled=disabled;
  this.draft.disabled=this.roomClosed||Boolean(blocked);
  this.send.disabled=disabled||(!this.draft.value.trim()&&!this.staged.length);
  }
 private renderTimeline(){
  const room=this.room;
  if(!room)return;
  const peer=this.recipient;
  const events=[
   ...room.messages.filter(m=>m.from===peer||m.to===peer).map(value=>({kind:"text",at:value.at,value} as const)),
   ...room.files.filter(f=>f.from===peer||f.to===peer).map(value=>({kind:"file",at:value.at,value} as const)),
  ].sort((a,b)=>Date.parse(a.at)-Date.parse(b.at));
  const snapshot=JSON.stringify([peer,events,Boolean(room.code)]);
  if(this.messageSnapshot===snapshot)return;
  const oldPeer=this.messages.dataset.peer;
  const nearEnd=this.messages.scrollHeight-this.messages.scrollTop-this.messages.clientHeight<45;
  this.messageSnapshot=snapshot;
  this.messages.dataset.peer=peer;
  this.messages.replaceChildren();
  for(const event of events){
   const value=event.value;
   const own=value.from===room.member;
   const row=element("div",own?"message mine":"message");
   const card=element("div","message-card");
   const time=element("time","",new Date(value.at).toLocaleTimeString(locale,{hour:"2-digit",minute:"2-digit"}));
   time.dateTime=value.at;
   const meta=element("div","message-meta muted");
   meta.append(element("span","",own?t("chatYou"):event.kind==="text"?event.value.name:event.value.fromName),time);
   card.append(meta);
   if(event.kind==="text"){
    const text=event.value.text;
    const link=safeLink(text);
    if(link){
     const anchor=element("a","message-body",text);
     anchor.href=link;anchor.rel="noopener noreferrer";anchor.target="_blank";card.append(anchor);
    }else card.append(element("div","message-body",text));
    const copy=button(t("copy"),"button secondary",()=>copyText(text,copy));
    copy.classList.add("message-copy");
    card.append(copy);
   }else{
    const file=event.value;
    const ext=file.name.split(".").at(-1)?.toLowerCase()??"";
    const kind=/^(apng|avif|gif|heic|jpeg|jpg|png|webp)$/.test(ext)?"imageAttachment":/^(m4v|mov|mp4|webm|mkv|avi)$/.test(ext)?"videoAttachment":"fileAttachment";
    const attachment=element("div","message-attachment");
    const badge=element("span","file-badge",t(kind));
    const details=element("div","attachment-meta");
    details.append(element("strong","",file.name),element("small","muted",sizeText(file.size)+" · "+t("expires")+" "+new Date(Math.min(Date.parse(file.expires),Date.parse(room.expires))).toLocaleTimeString(locale,{hour:"2-digit",minute:"2-digit"})));
    attachment.append(badge,details);
    const controls=element("div","attachment-actions");
    controls.append(button(t("download"),"button secondary",()=>void this.download(file)));
    const mime:Record<string,string>={jpg:"image/jpeg",jpeg:"image/jpeg",png:"image/png",gif:"image/gif",webp:"image/webp",avif:"image/avif",mp4:"video/mp4",webm:"video/webm"};
    const previewMime=Object.hasOwn(mime,ext)?mime[ext]:"";
    if(previewMime){
     const preview=button(t("filePreview"),"button secondary",()=>{
      preview.disabled=true;
      void this.download(file,previewMime).finally(()=>{preview.disabled=false;});
     });
     controls.append(preview);
    }
    if(own)controls.append(button(t("remove"),"button secondary",()=>void this.remove(file)));
    card.append(attachment,controls);
   }
   row.append(card);this.messages.append(row);
  }
  if(!events.length){
   const empty=element("div","chat-empty");
   const emptyTitle=element("h3","",t(peer?"noMessages":room.code?"readyToInvite":"waiting"));
   empty.append(emptyTitle);
   if(peer)empty.append(element("p","muted",t("chatPrivate")));
   if(!peer&&room.code){
    empty.append(element("p","muted",t("inviteScanHelp")),button(t("showInvite"),"button secondary",()=>this.openDetails()));
   }
   this.messages.append(empty);
  }
  if(nearEnd||oldPeer!==peer)this.messages.scrollTop=this.messages.scrollHeight;
 }
 private stageFiles(files:File[]){
  if(writeBlock())return;
  if(this.roomClosed||!this.onlinePeer){this.error(t("recipientUnavailable"));return;}
  const rejected=files.filter(file=>file.size>this.relayLimit);
  const accepted=files.filter(file=>file.size<=this.relayLimit);
  if(rejected.length)this.error(t("relayFileTooLarge").replace("{limit}",sizeText(this.relayLimit))+" "+rejected.map(f=>f.name).join(" · "));
  else this.status.textContent="";
  this.staged=[...this.staged,...accepted].slice(0,20);
  this.renderStaged();
 }
 private renderStaged(){
  this.attachments.replaceChildren(...this.staged.map((file,index)=>{
   const chip=element("div","draft-attachment");
   const remove=button("×","button secondary",()=>{this.staged.splice(index,1);this.renderStaged();});
   remove.setAttribute("aria-label",t("remove")+" "+file.name);
   chip.append(element("span","truncate",file.name),element("small","muted",sizeText(file.size)),remove);
   return chip;
  }));
  this.updateControls();
 }
 private async sendMessage(){
  const to=this.onlinePeer;
  if(this.send.disabled||!to)return;
  const text=this.draft.value.trim();
  if(new TextEncoder().encode(text).length>8192){this.error(t("chatTooLong"));return;}
  const files=this.staged;
  this.sending=true;
  this.updateControls();
  this.status.textContent="";
  try{
   if(text){
    await api("/api/rooms/"+this.id+"/text","POST",{to,text});
   }
   if(this.recipient===to){
    if(this.draft.value.trim()===text)this.draft.value="";
    this.staged=[];
   }else this.drafts.delete(to);
   for(const file of files)void this.sendRelayFile(file,to);
   void this.refresh();
  }catch(e){this.error(errorText(e));}
  finally{this.sending=false;this.renderStaged();}
 }
 private connect(){
  if(this.roomClosed)return;
  const url=new URL("/api/socket",location.href);
  url.protocol=location.protocol==="https:"?"wss:":"ws:";
  url.searchParams.set("room",this.id);
  const ws=new WebSocket(url);
  this.socket=ws;
  ws.onopen=()=>{if(this.direct)this.checkDirect();else if(this.room&&!this.roomClosed)this.render();};
  ws.onmessage=event=>{
   if(this.roomClosed)return;
   let data:ConferenceEvent|{type:"state"|"closed"|"call"|"pairEnded"|"signal";from:string;pair:string;probe?:boolean;data:Signal};
   try{data=JSON.parse(event.data);}catch{return;}
   if(data.type==="conference"){this.conference?.receive(data);return;}
   if(data.type==="call"){this.calls?.receive(data);return;}
   if(data.type==="state"||data.type==="closed"){void this.refresh();return;}
   if(data.type==="pairEnded"){
    if(data.pair===this.probeID){
     this.stopProbe();
     this.nextProbe=Date.now()+1200;
     this.setDirectState(this.onlinePeer?"checking":"waiting");
    }else{
     this.peers.get(data.pair)?.stop("cancelled",true);
     this.peers.delete(data.pair);this.signaling.delete(data.pair);
    }
    void this.refresh();
    return;
   }
   if(!this.direct||data.type!=="signal"||typeof RTCPeerConnection==="undefined")return;
   if(data.probe&&writeBlock(true))return;
   if(data.probe&&data.pair!==this.probeID){
    if(data.from!==this.onlinePeer)void this.refresh();
    this.stopProbe();
    this.probeID=data.pair;this.probeTarget=data.from;
    this.monitorProbe(data.pair);
   }
   const peer=this.makePeer(data.pair,undefined,undefined,Boolean(data.probe));
   const prior=this.signaling.get(data.pair)??Promise.resolve();
   const next=prior.then(()=>peer.signal(data.data)).catch(()=>undefined);
   this.signaling.set(data.pair,next);
  };
  ws.onclose=()=>{
   if(this.roomClosed||ws!==this.socket)return;
   this.conference?.disconnect();
   this.calls?.disconnect();
   this.calls?.update(undefined,false);
   void this.refresh();
   if(this.direct){
    this.stopProbe();
    this.setDirectState(this.onlinePeer?"unavailable":"waiting");
   }
   clearTimeout(this.socketTimer);
   this.socketTimer=window.setTimeout(()=>this.connect(),1700);
  };
 }
 private setDirectState(state:DirectState){
  this.directState=state;
  this.updateControls();
 }
 private stopProbe(){
  clearTimeout(this.probeTimer);
  const id=this.probeID;
  this.probeID="";
  this.probeTarget="";
  this.peers.get(id)?.stop("cancelled");
  this.peers.delete(id);this.signaling.delete(id);
 }
 private monitorProbe(id:string){
  clearTimeout(this.probeTimer);
  this.setDirectState("checking");
  this.probeTimer=window.setTimeout(()=>{
   if(this.probeID===id&&this.directState!=="ready")this.failProbe();
  },9500);
 }
 private failProbe(){
  this.stopProbe();
  this.nextProbe=Date.now()+12_000;
  this.setDirectState("unavailable");
 }
 private checkDirect(){
  if(this.roomClosed||writeBlock(true))return;
  const to=this.onlinePeer;
  if(!to){
   this.stopProbe();
   this.nextProbe=0;
   this.setDirectState("waiting");
   return;
  }
  if(typeof RTCPeerConnection==="undefined"){
   this.setDirectState("unavailable");
   return;
  }
  if(this.probeTarget&&this.probeTarget!==to)this.stopProbe();
  if(this.probeID||this.probePending||this.roomClosed)return;
  if(this.socket?.readyState!==WebSocket.OPEN){
   this.setDirectState("waiting");
   return;
  }
  if(this.room!.member>to){
   if(this.directState==="waiting"){
    this.setDirectState("checking");
    this.probeTimer=window.setTimeout(()=>{
     if(!this.probeID&&this.onlinePeer===to)this.setDirectState("unavailable");
    },11_000);
   }
   return;
  }
  if(this.nextProbe>Date.now())return;
  void this.startProbe(to);
 }
 private async startProbe(to:string){
  this.probePending=true;
  this.setDirectState("checking");
  try{
   const {id}=await api<{id:string}>("/api/direct","POST",{room:this.id,to,probe:true});
   if(this.onlinePeer!==to||this.roomClosed||writeBlock(true))return;
   this.probeID=id;this.probeTarget=to;
   this.monitorProbe(id);
   await this.makePeer(id,undefined,undefined,true,true).offer();
  }catch{if(this.onlinePeer===to&&!this.roomClosed)this.failProbe();}
  finally{this.probePending=false;}
 }
 private task(name:string){
  const card=element("div","task");
  const line=element("div","task-title");line.append(element("strong","truncate",name));
  const msg=note(t("waiting")),bar=element("progress","progress");bar.max=100;bar.value=0;bar.setAttribute("aria-label",t("progress"));
  const actions=element("div","task-actions");card.append(line,msg,bar,actions);this.progress.prepend(card);
  if(this.progress.children.length>40)this.progress.lastElementChild?.remove();
  return {card,line,msg,bar,actions};
 }
 private makePeer(id:string,file?:File,view?:ReturnType<RoomPage["task"]>,probe=false,initiator=false){
  const existing=this.peers.get(id);
  if(existing)return existing;
  let row=view;
  const transfer=new DirectTransfer(file,{
   signal:data=>{if(this.socket?.readyState===WebSocket.OPEN)this.socket.send(JSON.stringify({type:"signal",pair:id,data}));},
   status:status=>{
    if(probe&&this.probeID===id){
     if(status==="directReady"){clearTimeout(this.probeTimer);this.setDirectState("ready");}
     if(status==="directAway"||status==="cancelled")this.failProbe();
    }
    if(row)row.msg.textContent=t(status);
    if(row&&["done","cancelled","expired","downloadFailed","directOnly"].includes(status))row.actions.querySelectorAll(".cancel-task").forEach(b=>b.remove());
    if(["done","cancelled","expired","downloadFailed"].includes(status)){this.peers.delete(id);this.signaling.delete(id);}
   },
   progress:(n,total)=>{if(row){row.bar.value=total?n/total*100:100;row.msg.textContent=sizeText(n)+" / "+sizeText(total);}},
   incoming:(meta,accept,cancel)=>{
    if(probe){cancel();return;}
    row=this.task(meta.name);row.msg.textContent=sizeText(meta.size);
    const save=button(t("saveFile"),"button primary",()=>{save.disabled=true;void accept().then(()=>save.remove()).catch(error=>{save.disabled=false;row!.msg.textContent=t(error instanceof Error&&error.message==="directReceiveBusy"?"directReceiveBusy":"downloadFailed");});});
    row.actions.append(save,button(t("cancel"),"button secondary cancel-task",()=>{save.remove();cancel();}));
   },
   save:(name,blob)=>{if(row)row.actions.append(button(t("download"),"button primary",()=>downloadBlob(blob,name)));},
  },initiator,probe);
  this.peers.set(id,transfer);
  return transfer;
 }
 private sendDirectFiles(files:File[]){
  const blocked=writeBlock(true);
  if(blocked){this.error(t(blocked==="siteCapacityFull"?"directHeldForCapacity":blocked==="trafficExhausted"?"trafficClosed":blocked));return;}
  const to=this.onlinePeer;
  if(this.roomClosed||!to||this.directState!=="ready"){
   this.error(t("noDirectLarge").replace("{limit}",sizeText(this.relayLimit)));
   return;
  }
  this.status.textContent="";
  for(const file of files.slice(0,20))void this.sendDirectFile(file,to);
 }
 private async sendDirectFile(file:File,to:string){
  const row=this.task(file.name);
  let id="",aborted=false;
  const cancel=button(t("cancel"),"button secondary cancel-task",()=>{
   aborted=true;
   this.peers.get(id)?.stop("cancelled",true);
   if(id)void api("/api/jobs/"+id,"DELETE").catch(()=>undefined);
   row.msg.textContent=t("cancelled");cancel.remove();
  });
  row.actions.append(cancel);
  try{
   id=(await api<{id:string}>("/api/direct","POST",{room:this.id,to,name:file.name,size:file.size})).id;
   if(this.roomClosed)return;
   if(aborted){await api("/api/jobs/"+id,"DELETE");return;}
   const peer=this.makePeer(id,file,row);
   await peer.offer();
   if(!await peer.waitForDirect(8500))throw new ApiError("directUnavailable");
   if(aborted)return;
   await api("/api/direct/"+id+"/activate","POST");
   if(!aborted&&!this.roomClosed)peer.start();
  }catch(e){
   this.peers.get(id)?.stop("directUnavailable");
   this.peers.delete(id);this.signaling.delete(id);
   if(id)void api("/api/jobs/"+id,"DELETE").catch(()=>undefined);
   if(!aborted)row.msg.textContent=errorText(e);
   cancel.remove();
  }
 }
 private async sendRelayFile(file:File,to:string){
  if(file.size>this.relayLimit){
   this.error(t("relayFileTooLarge").replace("{limit}",sizeText(this.relayLimit)));
   return;
  }
  const row=this.task(file.name);
  const controller=new AbortController();
  let id="";
  const cancel=button(t("cancel"),"button secondary cancel-task",()=>{
   controller.abort();
   if(id)void api("/api/jobs/"+id,"DELETE").then(()=>this.refresh()).catch(()=>undefined);
   row.msg.textContent=t("cancelled");cancel.remove();
  });
  row.actions.append(cancel);
  try{
   id=(await api<{id:string}>("/api/relay","POST",{room:this.id,to,name:file.name,size:file.size})).id;
   if(controller.signal.aborted){await api("/api/jobs/"+id,"DELETE");return;}
   void this.refresh();
   await this.upload(id,file,row,controller.signal);
   row.card.remove();
   void this.refresh();
  }catch(e){
   if(!controller.signal.aborted){row.msg.textContent=errorText(e);if(id)void api("/api/jobs/"+id,"DELETE").catch(()=>undefined);}
  }finally{cancel.remove();}
 }
 private upload(id:string,file:File,row:ReturnType<RoomPage["task"]>,signal:AbortSignal){
  return new Promise<void>((resolve,reject)=>{
   const xhr=new XMLHttpRequest();xhr.open("PUT","/api/jobs/"+id+"/upload");
   xhr.upload.onprogress=(e)=>{row.bar.value=e.total?e.loaded/e.total*100:0;row.msg.textContent=sizeText(e.loaded)+" / "+sizeText(file.size);};
   xhr.onload=()=>{if(xhr.status>=200&&xhr.status<300)resolve();else{try{reject(new ApiError(JSON.parse(xhr.responseText).code));}catch{reject(new ApiError("uploadFailed"));}}};
   xhr.onerror=()=>reject(new ApiError("uploadFailed"));xhr.onabort=()=>reject(new ApiError("cancelled"));
   if(signal.aborted){reject(new ApiError("cancelled"));return;}
   signal.addEventListener("abort",()=>xhr.abort(),{once:true});xhr.send(file);
  });
 }
 private showPreview(file:FileInfo,blob:Blob,mime:string){
  this.activePreview?.close();
  const dialog=element("dialog","media-preview");
  dialog.setAttribute("aria-label",file.name);
  const url=URL.createObjectURL(new Blob([blob],{type:mime}));
  const toolbar=element("div","preview-toolbar");
  const title=element("strong","truncate",file.name);
  const save=button(t("download"),"button secondary",()=>{
   const anchor=element("a");anchor.href=url;anchor.download=file.name;dialog.append(anchor);anchor.click();anchor.remove();
  });
  const close=button(t("closePreview"),"button secondary",()=>dialog.close());
  toolbar.append(title,save,close);
  dialog.append(toolbar);
  if(mime.startsWith("image/")){
   const image=element("img");image.alt=file.name;image.src=url;dialog.append(image);
  }else{
   const video=element("video");video.controls=true;video.playsInline=true;video.src=url;dialog.append(video);
  }
  dialog.addEventListener("close",()=>{
   if(this.activePreview===dialog)this.activePreview=undefined;
   URL.revokeObjectURL(url);
   dialog.remove();
  },{once:true});
  this.activePreview=dialog;
  document.body.append(dialog);dialog.showModal();close.focus();
 }
 private async download(file:FileInfo,previewMime=""){
  const row=this.task(file.name);const controller=new AbortController();
  let id="";
  const cancel=button(t("cancel"),"button secondary cancel-task",()=>{controller.abort();if(id)void api("/api/jobs/"+id,"DELETE").catch(()=>undefined);row.msg.textContent=t("cancelled");cancel.remove();});
  row.actions.append(cancel);
  try{
   id=(await api<{id:string}>("/api/files/"+file.id+"/download","POST")).id;
   if(controller.signal.aborted){await api("/api/jobs/"+id,"DELETE");return;}
   const address="/api/jobs/"+id+"/download";
   if(previewMime){
    const response=await fetch(address,{signal:controller.signal,cache:"no-store"});
    if(!response.ok)throw new ApiError("downloadFailed");
    const blob=await response.blob();
    if(blob.size!==file.size||!await previewMatches(blob,previewMime))throw new ApiError("previewFormatInvalid");
    if(!this.roomClosed)this.showPreview(file,blob,previewMime);
    row.card.remove();
    return;
   }
   const a=element("a");a.href=address;a.download=file.name;document.body.append(a);a.click();a.remove();
   row.msg.textContent=t("download");
   for(let i=0;i<75&&!controller.signal.aborted;i++){
    await wait(800,controller.signal);
    const job=await api<{state:string;reason:string}>("/api/jobs/"+id);
    if(job.state==="done"){row.card.remove();break;}
    if(job.state==="failed")throw new ApiError(job.reason||"downloadFailed");
   }
  }catch(e){if(!controller.signal.aborted)row.msg.textContent=errorText(e);}
  cancel.remove();
 }
 private async remove(file:FileInfo){try{await api("/api/files/"+file.id,"DELETE");await Promise.all([this.refresh(),globalStatus()]);}catch(e){this.error(errorText(e));}}
 private async close(){if(!confirm(t("closeConfirm")))return;try{await api("/api/rooms/"+this.id,"DELETE");location.replace("/");}catch(e){this.error(errorText(e));}}
 private async leave(){try{await api("/api/rooms/"+this.id+"/leave","POST");}catch{/* allow navigation */}location.replace("/");}
}


async function previewMatches(blob:Blob,mime:string){
 const bytes=new Uint8Array(await blob.slice(0,4096).arrayBuffer());
 const starts=(prefix:number[])=>prefix.every((n,i)=>bytes[i]===n);
 const text=new TextDecoder("latin1").decode(bytes);
 switch(mime){
  case "image/jpeg":return starts([255,216,255]);
  case "image/png":return starts([137,80,78,71,13,10,26,10]);
  case "image/gif":return text.startsWith("GIF87a")||text.startsWith("GIF89a");
  case "image/webp":return text.startsWith("RIFF")&&text.slice(8,12)==="WEBP";
  case "image/avif":return text.slice(4,8)==="ftyp"&&/avif|avis/.test(text.slice(8,40));
  case "video/mp4":return text.slice(4,8)==="ftyp";
  case "video/webm":return starts([26,69,223,163])&&text.includes("webm");
  default:return false;
 }
}

const appRoot=document.querySelector<HTMLElement>("#app");
if(!appRoot)entry();
else if(appRoot.dataset.screen==="room"||appRoot.dataset.screen==="direct")new RoomPage(location.pathname.split("/")[2],appRoot,appRoot.dataset.screen==="direct");
