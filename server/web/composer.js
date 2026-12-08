'use strict';
// 첨부 초안은 현재 브라우저 메모리에만 보관합니다. 전송 전에는 서버 요청이 없습니다.
const composerDrafts=new Map();
let composerEpoch=0,composerPicker=null;

const ATTACH_CATEGORIES=[
 {id:'image',icon:'🖼️',label:'사진 · 이미지',sub:'PNG · JPG · GIF',accept:'image/*'},
 {id:'video',icon:'🎬',label:'동영상',sub:'MP4 · MOV · WebM',accept:'video/*'},
 {id:'audio',icon:'🎵',label:'오디오',sub:'MP3 · WAV · M4A',accept:'audio/*'},
 {id:'doc',icon:'📄',label:'문서 · 오피스',sub:'PDF · Word · 한글',accept:'application/pdf,application/msword,application/vnd.openxmlformats-officedocument.wordprocessingml.document,application/vnd.ms-excel,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,application/vnd.ms-powerpoint,application/vnd.openxmlformats-officedocument.presentationml.presentation,text/plain,text/csv,text/markdown,.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.hwp,.hwpx,.txt,.md,.csv,.rtf'},
 {id:'archive',icon:'📦',label:'압축 · 코드',sub:'ZIP · JSON · 소스',accept:'application/zip,application/x-7z-compressed,application/x-rar-compressed,application/gzip,application/json,application/xml,text/plain,text/html,text/css,text/javascript,.zip,.7z,.rar,.tar,.gz,.json,.xml,.yaml,.yml,.log,.js,.ts,.py,.go,.java,.cs,.c,.cpp,.sql'},
 {id:'any',icon:'📁',label:'모든 파일',sub:'형식 제한 없음',accept:''}
];

function fileTypeBadge(name,mime){
 const ext=((name||'').match(/\.([a-z0-9]{1,8})$/i)||[])[1]?.toLowerCase()||'';
 const m=(mime||'').toLowerCase();
 if(m.startsWith('image/')||/^(png|jpe?g|gif|webp|bmp|svg|heic|heif|ico|avif)$/.test(ext))return {icon:'🖼️',ext:(ext||'IMG').toUpperCase()};
 if(m.startsWith('video/')||/^(mp4|mov|webm|mkv|avi|wmv|m4v)$/.test(ext))return {icon:'🎬',ext:(ext||'VID').toUpperCase()};
 if(m.startsWith('audio/')||/^(mp3|wav|m4a|ogg|flac|aac|wma)$/.test(ext))return {icon:'🎵',ext:(ext||'AUD').toUpperCase()};
 if(m==='application/pdf'||ext==='pdf')return {icon:'📕',ext:'PDF'};
 if(/^(xlsx?|csv|ods)$/.test(ext))return {icon:'📊',ext:ext.toUpperCase()};
 if(/^(pptx?|odp)$/.test(ext))return {icon:'📽️',ext:ext.toUpperCase()};
 if(/^(docx?|hwp|hwpx|rtf|odt)$/.test(ext))return {icon:'📝',ext:ext.toUpperCase()};
 if(/^(zip|7z|rar|tar|gz|tgz|bz2|xz)$/.test(ext)||m.includes('zip')||m.includes('compressed'))return {icon:'📦',ext:(ext||'ZIP').toUpperCase()};
 if(/^(js|ts|jsx|tsx|py|go|java|kt|cs|c|cpp|h|hpp|rs|rb|php|sh|ps1|bat|sql|html?|css|json|xml|ya?ml|toml|ini|conf|log|md|txt)$/.test(ext)||m.startsWith('text/'))return {icon:'💻',ext:(ext||'TXT').toUpperCase()};
 return {icon:'📎',ext:(ext||'FILE').toUpperCase()};
}
window.ontechFileTypeBadge=fileTypeBadge;

function closeAttachMenu(){
 const menu=$('attach-menu'),btn=$('attach-button');
 if(!menu||menu.hidden)return;
 menu.hidden=true;
 btn?.classList.remove('open');
 btn?.setAttribute('aria-expanded','false');
}
function openFilePicker(accept){
 closeAttachMenu();
 if(!currentRoom||$('attach-button').disabled)return;
 composerPicker={room:currentRoom.id,owner:currentUser.id};
 const input=$('file-input');
 input.value='';
 if(accept)input.setAttribute('accept',accept);
 else input.removeAttribute('accept');
 input.click();
}
function buildAttachMenu(){
 const menu=$('attach-menu');if(!menu)return;
 menu.replaceChildren();
 for(const cat of ATTACH_CATEGORIES){
  const item=el('button','attach-menu-item');
  item.type='button';item.setAttribute('role','menuitem');
  item.append(el('span','attach-menu-icon',cat.icon),el('span','',cat.label),el('span','attach-menu-sub',cat.sub));
  item.addEventListener('click',()=>openFilePicker(cat.accept));
  menu.append(item);
 }
}
function toggleAttachMenu(){
 const menu=$('attach-menu'),btn=$('attach-button');
 if(!menu||!currentRoom||btn?.disabled)return;
 if(!menu.hidden){closeAttachMenu();return;}
 if(!menu.childElementCount)buildAttachMenu();
 menu.hidden=false;
 btn?.classList.add('open');
 btn?.setAttribute('aria-expanded','true');
}

function composerDraft(room=currentRoom){
 if(!room||!currentUser)return null;
 let d=composerDrafts.get(room.id);
 if(!d||d.owner!==currentUser.id){d={owner:currentUser.id,room:room.id,items:[],busy:false,pendingText:null,error:'',controller:null};composerDrafts.set(room.id,d);}
 return d;
}
function releaseComposerItem(item){if(item.url){URL.revokeObjectURL(item.url);item.url='';}}
function clearComposerDrafts(){
 closeAttachMenu();
 composerEpoch++;composerPicker=null;
 for(const d of composerDrafts.values()){d.controller?.abort();d.items.forEach(releaseComposerItem);}
 composerDrafts.clear();$('file-input').value='';$('attachment-drafts').replaceChildren();$('attachment-drafts').hidden=true;$('composer-status').hidden=true;
}
function clearComposerRoom(id){
 closeAttachMenu();
 const d=composerDrafts.get(id);if(!d)return;
 d.controller?.abort();d.items.forEach(releaseComposerItem);composerDrafts.delete(id);
 if(currentRoom?.id===id)renderComposerAttachments();
}
function composerIsCurrent(d){return currentUser?.id===d.owner&&currentRoom?.id===d.room&&composerDrafts.get(d.room)===d;}
function composerCanSend(){
 const r=currentRoom;if(!r||!currentUser||!['chat','direct','ai'].includes(r.kind)||r.can_send===false)return false;
 if(r.kind==='ai'){
  if(!aiCatalog.enabled||!effectiveAIModel(r))return false;
  if([activeAIRequest,activeAgentJob].some(q=>q&&q.room_id===r.id&&['queued','planning','running'].includes(q.status)))return false;
 }
 return true;
}
function syncComposer(){
 const d=currentRoom&&currentUser?composerDraft():null,busy=!!d?.busy,allowed=!!currentRoom&&['chat','direct','ai'].includes(currentRoom.kind)&&currentRoom.can_send!==false;
 if(!allowed||busy)closeAttachMenu();
 $('attach-button').disabled=!allowed||busy;$('message-text').disabled=!allowed||busy;
 $('send-button').disabled=!composerCanSend()||busy||(!$('message-text').value.trim()&&!d?.items.length);
 $('send-button').classList.toggle('sending',busy);$('send-button').setAttribute('aria-label',busy?'전송 중':'메시지 보내기');
 $('clear-ai-chat').disabled=busy;
 const aiUnavailable=currentRoom?.kind==='ai'&&!d?.error?(!aiCatalog.enabled?'관리자가 AI 대화를 활성화해야 합니다.':(!effectiveAIModel(currentRoom)?(aiFriends[0]?.unavailable_reason||'사용 가능한 AI 모델이 없습니다. 서버 설정 → AI 대화에서 설정 확인을 눌러 주세요.'):'')):'';
 const state=$('composer-status');state.textContent=d?.error||aiUnavailable||'';state.hidden=!state.textContent;
 $('message-form').setAttribute('aria-busy',String(busy));
}
function renderComposerAttachments(){
 const holder=$('attachment-drafts');holder.replaceChildren();
 const d=currentRoom&&currentUser?composerDraft():null;
 holder.hidden=!d?.items.length;
 for(const item of d?.items||[]){
  const card=el('div','attachment-draft'+(item.url?' image-draft':' file-draft'));
  if(item.url){const img=el('img','attachment-preview');img.src=item.url;img.alt=item.file.name;img.addEventListener('error',()=>{img.hidden=true;card.classList.add('preview-unavailable');});card.append(img);}
  else{
   const b=fileTypeBadge(item.file.name,item.file.type),badge=el('span','attachment-file-badge');
   badge.append(el('span','attachment-file-emoji',b.icon),el('span','attachment-file-ext',b.ext));
   card.append(badge);
  }
  const name=el('span','attachment-name',item.file.name);name.title=item.file.name;
  card.append(name,el('small','attachment-size',byteText(item.file.size)));
  const remove=el('button','attachment-remove','×');remove.type='button';remove.disabled=d.busy;remove.setAttribute('aria-label',item.file.name+' 첨부 취소');
  remove.addEventListener('click',()=>{if(d.busy||!composerIsCurrent(d))return;releaseComposerItem(item);d.items=d.items.filter(v=>v!==item);d.pendingText=null;d.error='';renderComposerAttachments();});
  card.append(remove);holder.append(card);
 }
 syncComposer();
}
function stageComposerFiles(files,roomID){
 if(!currentUser||!currentRoom||currentRoom.id!==roomID||!['chat','direct','ai'].includes(currentRoom.kind)||currentRoom.can_send===false)return;
 const d=composerDraft();if(d.busy)return;
 const ai=currentRoom.kind==='ai',maxFiles=ai?4:10;
 for(const file of files){
  if(d.items.length>=maxFiles){toast(ai?'AI 대화에서는 한 번에 파일 4개까지 첨부할 수 있습니다.':'한 번에 파일 10개까지 첨부할 수 있습니다.');break;}
  if(file.size>100*1024*1024||(ai&&d.items.reduce((n,v)=>n+v.file.size,0)+file.size>20*1024*1024)){toast(ai?'AI 첨부는 합계 20MB까지입니다.':'파일은 100MB까지 첨부할 수 있습니다.');continue;}
  if(d.items.some(v=>v.file.name===file.name&&v.file.size===file.size&&v.file.lastModified===file.lastModified))continue;
  const image=/^image\/(png|jpeg|gif|webp|bmp)$/.test(file.type)||(!file.type&&/\.(png|jpe?g|gif|webp|bmp)$/i.test(file.name));
  d.pendingText=null;d.items.push({file,id:crypto.randomUUID(),url:image?URL.createObjectURL(file):'',uploaded:false});
 }
 d.error='';renderComposerAttachments();
}
$('attach-button').addEventListener('click',e=>{e.stopPropagation();toggleAttachMenu();});
document.addEventListener('click',e=>{
 const menu=$('attach-menu');
 if(!menu||menu.hidden)return;
 if(!menu.contains(e.target)&&!$('attach-button').contains(e.target))closeAttachMenu();
});
document.addEventListener('keydown',e=>{if(e.key==='Escape')closeAttachMenu();});
$('file-input').addEventListener('change',()=>{
 const files=Array.from($('file-input').files||[]),picker=composerPicker;composerPicker=null;$('file-input').value='';
 if(picker?.owner!==currentUser?.id||picker?.room!==currentRoom?.id){if(files.length)toast('대화방이 바뀌어 첨부 선택을 취소했습니다.');return;}
 stageComposerFiles(files,picker.room);
});
$('message-text').addEventListener('input',syncComposer);
$('message-text').addEventListener('paste',e=>{
 if(!currentRoom||$('attach-button').disabled)return;
 const files=Array.from(e.clipboardData?.files||[]);
 if(!files.length)return;
 e.preventDefault();
 stageComposerFiles(files,currentRoom.id);
});
const composerBox=document.querySelector('.composer-box');
const dragTargets=[$('message-form'),$('messages')].filter(Boolean);
let dragDepth=0;
for(const t of dragTargets){
 t.addEventListener('dragenter',e=>{
  if(!currentRoom||$('attach-button').disabled||!e.dataTransfer?.types?.includes('Files'))return;
  e.preventDefault();dragDepth++;composerBox?.classList.add('drag-over');
 });
 t.addEventListener('dragover',e=>{
  if(!currentRoom||$('attach-button').disabled||!e.dataTransfer?.types?.includes('Files'))return;
  e.preventDefault();
 });
 t.addEventListener('dragleave',e=>{
  if(!e.dataTransfer?.types?.includes('Files'))return;
  dragDepth=Math.max(0,dragDepth-1);if(!dragDepth)composerBox?.classList.remove('drag-over');
 });
 t.addEventListener('drop',e=>{
  dragDepth=0;composerBox?.classList.remove('drag-over');
  if(!currentRoom||$('attach-button').disabled)return;
  const files=Array.from(e.dataTransfer?.files||[]);
  if(!files.length)return;
  e.preventDefault();
  stageComposerFiles(files,currentRoom.id);
 });
}
async function submitComposer(e){
 e?.preventDefault();closeAttachMenu();if(!composerCanSend())return;
 const room=currentRoom,d=composerDraft(),raw=$('message-text').value,epoch=composerEpoch;
 if(d.busy||(!raw.trim()&&!d.items.length))return;
 const items=[...d.items],text=raw.trim()||(room.kind==='ai'?'첨부한 파일을 확인하고 내용을 설명해 주세요.':'');
 if(text&&d.pendingText?.text!==text)d.pendingText={text,id:crypto.randomUUID()};
 const request=d.pendingText;d.busy=true;d.error='';d.controller=new AbortController();renderComposerAttachments();
 const live=()=>composerEpoch===epoch&&currentUser?.id===d.owner&&composerDrafts.get(room.id)===d;
 let complete=false;
 try{
  for(const item of items){
   if(!live())return;if(item.uploaded)continue;
   if(composerIsCurrent(d)){d.error=item.file.name+' · 업로드 중…';syncComposer();}
   const data=new FormData();data.append('file',item.file,item.file.name);
   await api('/rooms/'+room.id+'/files','POST',data,{'X-Client-ID':item.id},d.controller.signal);
   item.uploaded=true;
  }
  if(!live())return;
  if(text){
   if(composerIsCurrent(d)){d.error='메시지 전송 중…';syncComposer();}
   const result=await api('/rooms/'+room.id+'/messages','POST',{text,client_id:request.id},{},d.controller.signal);
   if(!live())return;
   if(room.kind==='ai'&&composerIsCurrent(d)){
    if(result?.agent_job)trackAgentJob(result.agent_job);else if(result?.request)trackAIRequest(result.request);
   }
  }
  complete=true;d.pendingText=null;d.error='';
  if(drafts.get(room.id)===raw)drafts.delete(room.id);
  if(composerIsCurrent(d)&&$('message-text').value===raw){$('message-text').value='';drafts.delete(room.id);sizeComposer();}
 }catch(err){
  if(!live())return;
  const sent=items.filter(v=>v.uploaded).length;
  d.error=(sent?sent+'개 첨부는 전송되었습니다. ':'')+'전송 실패 · '+err.message+' 다시 전송하면 남은 항목을 재시도합니다.';
  if(!raw.trim()&&text){drafts.set(room.id,text);if(composerIsCurrent(d))$('message-text').value=text;}
 }finally{
  const remove=complete?items:items.filter(v=>v.uploaded);
  for(const item of remove){releaseComposerItem(item);d.items=d.items.filter(v=>v!==item);}
  d.busy=false;d.controller=null;
  if(live()){
   if(composerIsCurrent(d)){renderComposerAttachments();sizeComposer();await reloadMessages(true).catch(()=>{});}
   refreshRooms().catch(()=>{});
  }
 }
}
$('message-form').addEventListener('submit',submitComposer);
renderComposerAttachments();
