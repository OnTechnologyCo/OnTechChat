'use strict';
let friendList=[], currentTab='friends', previousMainTab='friends', syncTimer=null, friendsSerial=0, roomsSerial=0, messengerEpoch=0;
let displayedMessages=[], loadingOlder=false, pageHasMore=false, readSending=0, lastReadSent=0;
const drafts=new Map();
let aiCatalog={enabled:false,default_model_id:'',models:[]},aiFriends=[],activeAIRequest=null,aiPollTimer=null;
let activeAgentJob=null,agentPollTimer=null,aiElapsedTimer=null,aiLogOpen=false;
$('notification-options-button').addEventListener('click',()=>{
 if(/OnTechChatAndroid\/1\.[1-9]/.test(navigator.userAgent)) location.href='ontechchat://notification-settings';
 else toast('Android 앱 1.1.0 이상에서 메뉴 → 알림 미리보기·소리를 열어 주세요.');
});
const isChat=r=>!!r&&(r.kind==='chat'||r.kind==='direct');
const shownName=u=>u?.display_name||u?.username||'사용자';
const roleLabel=role=>role==='superadmin'?'최고관리자':role==='admin'?'관리자':'';
const roomTime=t=>{const d=new Date(t*1000),today=new Date();return d.toDateString()===today.toDateString()?d.toLocaleTimeString('ko-KR',{hour:'numeric',minute:'2-digit'}):d.toLocaleDateString('ko-KR',{month:'numeric',day:'numeric'});};
const presenceLabel=p=>({online:'온라인',away:'자리비움',busy:'바쁨',offline:'오프라인',working:'응답 중',ready:'대화 가능'}[p]||'오프라인');
const aiMoodDisplay=(m,p=null)=>({
 happy:'😊 기쁨',joyful:'😄 즐거움',delighted:'🥰 반가움',cheerful:'😁 활기참',
 grateful:'🙏 감사',touched:'🥺 감동',hopeful:'🌱 기대',relieved:'😮‍💨 안도',
 satisfied:'😌 만족',proud:'✨ 뿌듯',blissful:'☀️ 행복',warm:'💛 따뜻함',
 excited:'🎉 신남',thrilled:'🤩 들뜸',energetic:'⚡ 에너지 넘침',passionate:'🔥 열정',
 motivated:'💪 의욕',inspired:'💡 영감',creative:'🎨 창의적',adventurous:'🧭 모험심',
 confident:'😎 자신감',triumphant:'🏆 성취감',
 curious:'🧐 호기심',intrigued:'🔎 흥미진진',focused:'🎯 집중',absorbed:'🧠 몰입',
 analytical:'📊 분석 중',thoughtful:'🤔 사색',contemplative:'🌙 깊은 생각',studious:'📚 탐구',
 alert:'👀 예리함',determined:'😤 결연함',
 calm:'🍃 평온',peaceful:'☁️ 차분함',relaxed:'☕ 여유',cozy:'🧸 포근함',
 nostalgic:'🎞️ 아련함',dreamy:'🌌 몽글몽글',serene:'🌊 고요함',gentle:'🌸 온화함',
 playful:'😜 장난기',amused:'😆 웃김',witty:'😏 재치',mischievous:'😈 짓궂음',
 silly:'🤪 엉뚱함',friendly:'🤝 친근함',affectionate:'💕 다정함',shy:'😳 수줍음',
 surprised:'😲 놀람',amazed:'🤯 경이로움',empathetic:'🫂 공감',supportive:'📣 응원',
 concerned:'😟 걱정',anxious:'😰 긴장',
 busy:'💨 바쁨',overwhelmed:'😵‍💫 정신없음',tired:'😴 피곤',sleepy:'😪 졸림',
 bored:'🥱 심심',melancholy:'🌧️ 센치함',offline:'연결 필요'
}[m]||(p?.mood_label?((p.mood_emoji?p.mood_emoji+' ':'')+p.mood_label):'대화 가능'));
function presenceBadge(p,customLabel=''){
 const key=p||'offline';
 const badge=el('span','presence-badge '+key);
 badge.append(el('i','presence-badge-dot'),document.createTextNode(customLabel||presenceLabel(key)));
 return badge;
}
function currentAIName(){
 return (aiFriends[0]?.name||'온테크 AI').trim()||'온테크 AI';
}
function currentAIAvatarRevision(){
 return aiFriends[0]?.avatar_revision||currentUser?.ai_avatar_revision||'';
}
function currentAIStatusMessage(){
 return currentUser?.ai_status_message||aiFriends[0]?.status_message||aiFriends[0]?.live_status_message||'';
}
function currentAIMood(){
 const active=!!(activeAIRequest&&['queued','running'].includes(activeAIRequest.status))||!!(activeAgentJob&&['queued','planning','running'].includes(activeAgentJob.status));
 if(active)return {mood:'focused',label:'🔥 작업 중…',presence:'working'};
 const p=aiFriends[0];
 if(!p?.available)return {mood:'offline',label:'연결 필요',presence:'offline'};
 const mood=p.mood||'curious';
 return {mood,label:aiMoodDisplay(mood,p),presence:p.presence||'online'};
}
function currentAIPresence(){
 return currentAIMood().presence;
}
const avatarBlobCache=new Map(),avatarBlobPending=new Map();
let lastRenderedAIAvatarRev='',lastRenderedAIName='';
function clearAvatarCache(){
 for(const entry of avatarBlobCache.values())try{URL.revokeObjectURL(entry.url||entry);}catch{}
 avatarBlobCache.clear();avatarBlobPending.clear();lastRenderedAIAvatarRev='';lastRenderedAIName='';
}
function makeAvatarMediaEl(url,mime,alt=''){
 if(typeof mime==='string'&&mime.toLowerCase().startsWith('video/')){
  const v=el('video','avatar-video');
  v.src=url;v.autoplay=true;v.loop=true;v.muted=true;v.playsInline=true;
  v.setAttribute('autoplay','');v.setAttribute('loop','');v.setAttribute('muted','');v.setAttribute('playsinline','');
  v.setAttribute('disablepictureinpicture','');v.preload='auto';
  if(alt)v.setAttribute('aria-label',alt);
  v.addEventListener('loadeddata',()=>{v.play().catch(()=>{});},{once:true});
  v.play().catch(()=>{});
  return v;
 }
 const img=el('img');img.src=url;img.alt=alt;
 return img;
}
function loadAvatarInto(node,src){
 const cached=avatarBlobCache.get(src);
 if(cached&&cached.url){
  node.replaceChildren(makeAvatarMediaEl(cached.url,cached.mime));
  return;
 }
 let p=avatarBlobPending.get(src);
 if(!p){
  p=fetch(src,{credentials:'same-origin',cache:'force-cache'}).then(async r=>{
   if(!r.ok)return null;
   const ct=(r.headers.get('Content-Type')||'').split(';')[0].trim().toLowerCase();
   const b=await r.blob();
   if(!b||!b.size)return null;
   return {blob:b,mime:ct||(b.type||'image/jpeg').toLowerCase()};
  }).then(res=>{
   avatarBlobPending.delete(src);
   if(!res)return null;
   const u=URL.createObjectURL(res.blob);
   const entry={url:u,mime:res.mime};
   // Evict older revisions of the same avatar path to avoid leaking memory
   const base=src.split('?')[0]+'?';
   for(const [k,old] of avatarBlobCache.entries()){
    if(k!==src&&k.startsWith(base)){try{URL.revokeObjectURL(old.url||old);}catch{}avatarBlobCache.delete(k);}
   }
   avatarBlobCache.set(src,entry);
   return entry;
  }).catch(()=>{avatarBlobPending.delete(src);return null;});
  avatarBlobPending.set(src,p);
 }
 p.then(entry=>{
  if(!entry||!entry.url||!node.isConnected)return;
  node.replaceChildren(makeAvatarMediaEl(entry.url,entry.mime));
 });
}
function avatarNode(user,size='',kind='',presence=''){
 const color=['mint','rose','violet','gold','slate','blue'].includes(user?.avatar_color)?user.avatar_color:'blue';
 const node=el('span','avatar '+color+' '+size+' '+kind);node.setAttribute('aria-hidden','true');
 node.textContent=kind==='auth'?'#':kind==='group'?'☷':kind==='ai'?'AI':Array.from(shownName(user))[0];
 if(kind==='ai'){
  const rev=user?.avatar_revision||user?.ai_avatar_revision||currentAIAvatarRevision();
  if(/^[a-f0-9]{16}$/.test(rev))loadAvatarInto(node,'/api/ai/avatar?v='+rev);
 }else if(user?.avatar_revision&&/^[a-zA-Z0-9_-]+$/.test(user.id)&&/^[a-f0-9]{16}$/.test(user.avatar_revision)){
  loadAvatarInto(node,'/api/users/'+encodeURIComponent(user.id)+'/avatar?v='+user.avatar_revision);
 }
 if(!presence)return node;
 const wrap=el('span','avatar-wrap '+(size||''));
 const dot=el('span','status-dot '+presence);dot.title=presenceLabel(presence);dot.setAttribute('aria-label',presenceLabel(presence));
 wrap.append(node,dot);
 return wrap;
}
let sseReconnectTimer=null,sseOfflineTimer=null,sseRetryDelay=2000,lastSSEAt=0;
function clearSSETimers(){clearTimeout(sseReconnectTimer);clearTimeout(sseOfflineTimer);sseReconnectTimer=sseOfflineTimer=null;}
function resetMessenger(){clearAvatarCache();if($('header-avatar')){$('header-avatar').dataset.avatarBase='';$('header-avatar').dataset.avatarPresence='';}if(typeof clearComposerDrafts==='function')clearComposerDrafts();if(typeof resetAutoHelp==='function')resetAutoHelp();if(typeof closeConversationHelp==='function')closeConversationHelp();messengerEpoch++;clearSSETimers();lastSSEAt=0;sseRetryDelay=2000;friendList=[];aiFriends=[];friendsSerial++;roomsSerial++;clearTimeout(syncTimer);clearTimeout(aiPollTimer);clearTimeout(agentPollTimer);clearInterval(aiElapsedTimer);aiPollTimer=agentPollTimer=aiElapsedTimer=null;activeAIRequest=activeAgentJob=null;aiLogOpen=false;aiCatalog={enabled:false,default_model_id:'',models:[]};displayedMessages=[];drafts.clear();currentTab='friends';previousMainTab='friends';$('workspace').classList.remove('chat-open');$('friend-list').replaceChildren();$('my-profile').replaceChildren();$('settings-profile').replaceChildren();$('ai-tab-friends')?.replaceChildren();$('ai-room-list')?.replaceChildren();$('list-search').value='';$('ai-controls').hidden=true;if($('ai-activity-log')){$('ai-activity-log').hidden=true;$('ai-activity-log').replaceChildren();}syncAITabAvailability();lastReadSent=readSending=0;}
async function enter(user){
 currentUser=user;$('login-screen').hidden=true;$('workspace').hidden=false;$('account-name').textContent=user.username;$('admin-button').hidden=!['admin','superadmin'].includes(user.role);$('settings-button').hidden=user.role!=='superadmin';
 switchTab('friends',false);connectEvents();await Promise.all([refreshFriends(),refreshRooms(),refreshAICatalog(),refreshAIFriends()]);
 const query=new URLSearchParams(location.search),room=roomList.find(r=>r.id===query.get('room'));if(room)await selectRoom(room,false);
 if(user.role==='superadmin'&&query.get('settings')==='1')await showSettings();
 if(query.get('help')==='1'&&typeof openHelpGuide==='function')openHelpGuide(query.get('tab')||'start');
}
function setConnection(text,ok){$('connection').textContent=text;$('connection').classList.toggle('connected',!!ok);}
function scheduleSync(){clearTimeout(syncTimer);syncTimer=setTimeout(async()=>{if(!currentUser)return;try{await Promise.all([refreshFriends(),refreshRooms(),refreshAICatalog(),refreshAIFriends()]);if(currentRoom&&!document.hidden)await reloadMessages();}catch(e){toast(e.message);}},180);}
function markSSEAlive(){
 clearTimeout(sseOfflineTimer);sseOfflineTimer=null;
 clearTimeout(sseReconnectTimer);sseReconnectTimer=null;
 sseRetryDelay=2000;lastSSEAt=Date.now();
 setConnection('실시간 연결됨',true);
}
function scheduleSSEReconnect(){
 if(!currentUser||sseReconnectTimer)return;
 const delay=sseRetryDelay,epoch=messengerEpoch;
 sseRetryDelay=Math.min(sseRetryDelay*2,10000);
 sseReconnectTimer=setTimeout(()=>{sseReconnectTimer=null;if(currentUser&&epoch===messengerEpoch)connectEvents();},delay);
}
function connectEvents(){
 if(!currentUser)return;
 clearTimeout(sseReconnectTimer);sseReconnectTimer=null;
 if(stream){try{stream.close();}catch{}}
 const epoch=messengerEpoch,es=new EventSource('/api/events');
 stream=es;
 es.addEventListener('ready',()=>{if(stream!==es||epoch!==messengerEpoch)return;markSSEAlive();scheduleSync();});
 es.addEventListener('sync',()=>{if(stream!==es||epoch!==messengerEpoch)return;markSSEAlive();if(typeof checkConversationHelp==='function')checkConversationHelp();scheduleSync();});
 es.addEventListener('heartbeat',()=>{if(stream!==es||epoch!==messengerEpoch)return;markSSEAlive();if(!document.hidden)scheduleSync();});
 es.addEventListener('logout',()=>{if(stream!==es||epoch!==messengerEpoch)return;resetSession();toast('세션이 종료되었습니다. 다시 로그인해 주세요.');});
 es.onerror=()=>{
  if(stream!==es||epoch!==messengerEpoch||!currentUser)return;
  if(!sseOfflineTimer){
   sseOfflineTimer=setTimeout(()=>{sseOfflineTimer=null;if(stream===es&&currentUser&&es.readyState!==EventSource.OPEN)setConnection('연결 복구 중',false);},4000);
  }
  if(es.readyState===EventSource.CLOSED){
   try{es.close();}catch{}
   scheduleSSEReconnect();
  }
 };
}
function ensureSSEHealthy(){
 if(!currentUser||document.hidden)return;
 if(!stream||stream.readyState===EventSource.CLOSED||(lastSSEAt>0&&Date.now()-lastSSEAt>40000)){
  sseRetryDelay=2000;connectEvents();
 }
}
document.addEventListener('visibilitychange',()=>{if(!document.hidden)ensureSSEHealthy();});
window.addEventListener('online',()=>ensureSSEHealthy());
async function refreshFriends(){const seq=++friendsSerial,epoch=messengerEpoch;const rows=await api('/friends');if(!currentUser||epoch!==messengerEpoch||seq!==friendsSerial)return;friendList=rows;const me=rows.find(u=>u.id===currentUser.id);if(me)currentUser={...currentUser,...me};renderFriends();renderSettingsProfile();if(currentRoom?.kind==='ai'){updateChatHeader();}}
async function refreshAIFriends(){try{aiFriends=await api('/ai/friends');}catch(e){aiFriends=[];if(e.status===401)throw e;}if(currentUser){const prevRev=lastRenderedAIAvatarRev,prevName=lastRenderedAIName;if(aiFriends[0]){currentUser.ai_avatar_revision=aiFriends[0].avatar_revision||'';currentUser.ai_status_message=aiFriends[0].status_message||'';}const nextRev=currentAIAvatarRevision(),nextName=currentAIName();syncAITabAvailability();renderFriends();renderAITab();if(currentRoom?.kind==='ai'){updateChatHeader();if(nextRev!==prevRev||nextName!==prevName){lastRenderedAIAvatarRev=nextRev;lastRenderedAIName=nextName;renderTimeline();}}}}
async function openAIFriend(profile){if(!profile?.available){toast(profile?.unavailable_reason||'현재 AI 친구를 사용할 수 없습니다.');return;}const out=await api('/ai/friends/'+encodeURIComponent(profile.id)+'/open','POST',{});await refreshRooms();switchTab(isAIEnabled()?'ai':'chats',false);const room=roomList.find(r=>r.id===out.id);if(room)await selectRoom(room);}
async function refreshRooms(){const seq=++roomsSerial,epoch=messengerEpoch;const rows=await api('/rooms');if(!currentUser||epoch!==messengerEpoch||seq!==roomsSerial)return;roomList=rows;
 if(currentRoom){const next=rows.find(r=>r.id===currentRoom.id);if(!next){closeConversation(false);toast('대화 목록이 변경되었습니다.');}else{currentRoom=next;updateChatHeader();if(next.kind==='ai'){trackAIRequest(next.ai_request||null);trackAgentJob(next.agent_job||null);}}}
 renderRooms();
}
function isAIEnabled(){
 return !!aiCatalog.enabled;
}
function syncAITabAvailability(){
 const enabled=isAIEnabled(),btn=$('ai-tab-button');
 if(btn){
  btn.disabled=!enabled;
  if(enabled){btn.removeAttribute('aria-disabled');btn.title='AI 대화';}
  else{btn.setAttribute('aria-disabled','true');btn.title='서버에서 AI 기능이 비활성화되어 있습니다.';}
 }
 if($('ai-tab-start-button'))$('ai-tab-start-button').hidden=!aiCatalog.enabled||!aiCatalog.models.length;
 if(!enabled&&currentTab==='ai')switchTab('chats',false);
}
function switchTab(tab,close=true){
 if(!['friends','chats','ai','preferences'].includes(tab))return;
 if(tab==='ai'&&!isAIEnabled()){toast('서버에서 AI 기능이 비활성화되어 있습니다.');return;}
 if(close&&currentRoom)closeConversation(false);
 if(tab!=='preferences')previousMainTab=tab;
 currentTab=tab;
 $('tab-title').textContent={friends:'친구',chats:'채팅',ai:'AI 대화',preferences:'메뉴 · 설정'}[tab];
 for(const name of ['friends','chats','ai','preferences'])if($(name+'-panel'))$(name+'-panel').hidden=name!==tab;
 document.querySelectorAll('.tab-button').forEach(b=>{const active=b.dataset.tab===tab;b.classList.toggle('active',active);b.setAttribute('aria-selected',String(active));});
 if($('open-menu-button')){$('open-menu-button').classList.toggle('active',tab==='preferences');$('open-menu-button').setAttribute('aria-pressed',String(tab==='preferences'));}
 if($('menu-back-button'))$('menu-back-button').hidden=tab!=='preferences';
 $('list-search').closest('label').hidden=tab==='preferences';
 $('new-room-button').hidden=tab==='preferences'||tab==='ai';
 $('list-search').value='';
 $('list-search').placeholder=tab==='friends'?'이름 또는 아이디 검색':tab==='ai'?'AI 대화 검색':'대화방 · 최근 메시지 검색';
 $('list-search').setAttribute('aria-label',tab==='friends'?'친구 검색':tab==='ai'?'AI 대화 검색':'채팅 검색');
 renderFriends();renderRooms();renderAITab();renderSettingsProfile();
 if(close&&location.search)history.replaceState({tab},'', '/');
}
function ontechToggleMenu(){
 if(!currentUser||$('workspace').hidden)return false;
 if(currentTab==='preferences'){
  switchTab(previousMainTab==='ai'&&!isAIEnabled()?'friends':previousMainTab,false);
  return true;
 }
 switchTab('preferences',true);
 return true;
}
window.ontechToggleMenu=ontechToggleMenu;
function rowProfile(u,me=false){const b=el('button',me?'my-profile-card':'friend-row');b.type='button';const presence=u.presence||(me?'online':'offline');b.append(avatarNode(u,'','',presence));const text=el('span','row-text');const name=el('strong','',shownName(u));if(roleLabel(u.role))name.append(el('span','role-tag',roleLabel(u.role)));if(me)name.append(el('span','my-tag','나'));const sub=u.status_message?presenceLabel(presence)+' · '+u.status_message:presenceLabel(presence)+' · @'+u.username;text.append(name,el('small','',sub));b.append(text);if(!me&&u.favorite)b.append(el('span','friend-star','★'));b.addEventListener('click',()=>showProfile(u));b.addEventListener('dblclick',()=>{if(!me)openDirect(u).catch(e=>toast(e.message));});return b;}
function renderFriends(){if(!currentUser)return;$('my-profile').replaceChildren(rowProfile(currentUser,true));const list=$('friend-list');list.replaceChildren();const q=$('list-search').value.trim().toLocaleLowerCase();const all=friendList.filter(u=>u.id!==currentUser.id&&!u.disabled);const matching=all.filter(u=>[shownName(u),u.username,u.status_message].some(v=>(v||'').toLocaleLowerCase().includes(q)));const cmp=(a,b)=>shownName(a).localeCompare(shownName(b),'ko');const favorite=matching.filter(u=>u.favorite).sort(cmp),others=matching.filter(u=>!u.favorite).sort(cmp);
 const section=(title,rows)=>{if(!rows.length)return;const label=el('div','section-label');label.append(el('span','',title),el('span','',String(rows.length)));list.append(label);rows.forEach(u=>list.append(rowProfile(u)));};
 section('즐겨찾기',favorite);section(q?'검색 결과':'친구',others);if(!matching.length)list.append(el('p','list-empty',q?'검색된 친구가 없습니다.':'등록된 친구가 없습니다.\n관리자가 사용자를 추가하면 여기에 표시됩니다.'));
}
function renderSettingsProfile(){if(currentUser)$('settings-profile').replaceChildren(rowProfile(currentUser,true));}
function attachRoomLongPress(button,room){
 let timer=null,startX=0,startY=0;
 const cancel=()=>{if(timer){clearTimeout(timer);timer=null;}};
 button.addEventListener('pointerdown',e=>{if(e.pointerType==='mouse'&&e.button!==0)return;button.dataset.longPressed='0';startX=e.clientX;startY=e.clientY;cancel();timer=setTimeout(()=>{timer=null;if(!button.isConnected||!currentUser)return;button.dataset.longPressed='1';showRoomActions(room);try{navigator.vibrate?.(18);}catch{}},550);});
 button.addEventListener('pointermove',e=>{if(Math.abs(e.clientX-startX)>12||Math.abs(e.clientY-startY)>12)cancel();});
 for(const name of ['pointerup','pointercancel','pointerleave','contextmenu'])button.addEventListener(name,cancel);
}
function renderRoomItem(room){
 const b=el('button','room-button'+(currentRoom?.id===room.id?' active':''));b.type='button';b.setAttribute('aria-label',room.name+(room.unread?' · 읽지 않은 메시지 '+room.unread+'개':''));const avatarKind=room.kind==='auth'?'auth':room.kind==='chat'?'group':room.kind==='ai'?'ai':'';const avatarPresence=room.kind==='direct'?(room.peer?.presence||'offline'):room.kind==='ai'?(aiFriends[0]?.available?'online':'offline'):'';b.append(avatarNode(room.peer||{display_name:room.name},'',avatarKind,avatarPresence));const text=el('span','row-text');const title=el('b','',room.name);if(room.kind==='ai')title.append(el('span','ai-room-badge','AI'));if(room.pinned)title.append(el('span','room-pin','  ⌖'));const emptyText=room.kind==='auth'?'나에게만 보이는 수신 메일':room.kind==='ai'?'AI에게 질문해 보세요':'대화를 시작해 보세요';text.append(title,el('small','',room.last_message||emptyText));const side=el('span','room-side');side.append(el('time','room-time',roomTime(room.updated_at||room.created_at)));if(room.unread)side.append(el('span','unread',room.unread>99?'99+':String(room.unread)));b.append(text,side);attachRoomLongPress(b,room);b.addEventListener('click',()=>{if(b.dataset.longPressed==='1'){b.dataset.longPressed='0';return;}selectRoom(room).catch(e=>toast(e.message));});b.addEventListener('contextmenu',e=>{e.preventDefault();if(b.dataset.longPressed!=='1')showRoomActions(room);});return b;
}
function renderRooms(){const list=$('room-list');list.replaceChildren();const q=currentTab==='chats'?$('list-search').value.trim().toLocaleLowerCase():'';const nonAI=roomList.filter(r=>r.kind!=='ai');const rows=nonAI.filter(r=>[r.name,r.last_message,r.peer?.username].some(v=>(v||'').toLocaleLowerCase().includes(q)));$('chat-count').textContent=String(nonAI.length);
 for(const room of rows)list.append(renderRoomItem(room));
 if(!rows.length)list.append(el('p','list-empty',q?'검색된 대화가 없습니다.':'친구를 선택해 새로운 대화를 시작하세요.'));
 const total=nonAI.reduce((n,r)=>n+(r.unread||0),0);$('total-unread').hidden=!total;$('total-unread').textContent=total>99?'99+':String(total);
 renderAITab();
}
function renderAITab(){
 const friendsBox=$('ai-tab-friends'),list=$('ai-room-list');
 if(!friendsBox||!list||!currentUser)return;
 friendsBox.replaceChildren();list.replaceChildren();
 const q=currentTab==='ai'?$('list-search').value.trim().toLocaleLowerCase():'';
 const aiRows=aiFriends.filter(p=>[p.name,p.description].some(v=>(v||'').toLocaleLowerCase().includes(q)));
 if(aiRows.length){
  const label=el('div','section-label');label.append(el('span','','AI 친구'),el('span','',String(aiRows.length)));friendsBox.append(label);
  for(const p of aiRows){
   const row=el('div','ai-friend-card');
   const b=el('button','friend-row ai-friend-row');b.type='button';
   const aiPresence=p.available?(p.presence||'online'):'offline';
   b.append(avatarNode({display_name:p.name,avatar_revision:p.avatar_revision},'','ai',aiPresence));
   const text=el('span','row-text');
   const moodText=p.available?aiMoodDisplay(p.mood||'curious',p):'연결 필요';
   const subText=p.available?(moodText+' · '+(p.status_message||p.live_status_message||p.description||'AI 대화')):(p.unavailable_reason||'현재 사용 불가');
   text.append(el('strong','',p.name),el('small','',subText));
   b.append(text);if(!p.available)b.classList.add('unavailable');
   b.addEventListener('click',()=>openAIFriend(p).catch(e=>toast(e.message)));
   const editBtn=el('button','ai-profile-btn','프로필');editBtn.type='button';editBtn.title='AI 프로필·감정·기억 보기';
   editBtn.addEventListener('click',e=>{e.stopPropagation();showAIProfile();});
   row.append(b,editBtn);
   friendsBox.append(row);
  }
 }
 const rooms=roomList.filter(r=>r.kind==='ai'&&[r.name,r.last_message].some(v=>(v||'').toLocaleLowerCase().includes(q)));
 if($('ai-chat-count'))$('ai-chat-count').textContent=String(roomList.filter(r=>r.kind==='ai').length);
 for(const room of rooms)list.append(renderRoomItem(room));
 if(!rooms.length&&!aiRows.length)list.append(el('p','list-empty',q?'검색된 AI 대화가 없습니다.':'위 버튼으로 새 AI 대화를 시작해 보세요.'));
}
async function selectRoom(room,navigate=true){if(!room||!currentUser)return;if(currentRoom)drafts.set(currentRoom.id,$('message-text').value);if(currentRoom?.id!==room.id){displayedMessages=[];lastReadSent=0;loadingSerial++;clearTimeout(aiPollTimer);clearTimeout(agentPollTimer);clearInterval(aiElapsedTimer);aiPollTimer=agentPollTimer=aiElapsedTimer=null;activeAIRequest=activeAgentJob=null;aiLogOpen=false;if($('ai-activity-log')){$('ai-activity-log').hidden=true;$('ai-activity-log').replaceChildren();}}
 if(typeof resetAutoHelp==='function')resetAutoHelp();currentRoom=room;$('message-text').value=drafts.get(room.id)||'';$('workspace').classList.add('chat-open');$('chat-welcome').hidden=true;document.querySelector('.chat-header').hidden=false;$('messages').hidden=false;$('new-message-jump').hidden=true;updateChatHeader();sizeComposer();renderRooms();if(typeof renderComposerAttachments==='function')renderComposerAttachments();
 if(navigate&&location.protocol.startsWith('http'))history.pushState({room:room.id},'', '/?room='+encodeURIComponent(room.id));await reloadMessages(true);if(currentRoom?.id===room.id&&room.kind==='ai'){trackAIRequest(room.ai_request||null);trackAgentJob(room.agent_job||null);}
}
function closeConversation(navigate=true){if(typeof resetAutoHelp==='function')resetAutoHelp();if(currentRoom)drafts.set(currentRoom.id,$('message-text').value);currentRoom=null;loadingSerial++;displayedMessages=[];clearTimeout(aiPollTimer);clearTimeout(agentPollTimer);clearInterval(aiElapsedTimer);aiPollTimer=agentPollTimer=aiElapsedTimer=null;activeAIRequest=activeAgentJob=null;aiLogOpen=false;$('workspace').classList.remove('chat-open');$('chat-welcome').hidden=false;document.querySelector('.chat-header').hidden=true;$('messages').hidden=true;$('messages').replaceChildren();$('message-form').hidden=true;$('auth-note').hidden=true;$('ai-controls').hidden=true;if($('ai-activity-log')){$('ai-activity-log').hidden=true;$('ai-activity-log').replaceChildren();}$('new-message-jump').hidden=true;if(navigate)history.replaceState({tab:'chats'},'', '/');renderRooms();}
function updateChatHeader(){const r=currentRoom;if(!r)return;const ai=r.kind==='ai';$('room-title').textContent=r.name;$('room-kind').textContent=r.kind==='direct'?'1:1 CHAT':r.kind==='auth'?'PRIVATE INBOX':ai?'AI CHAT':'GROUP CHAT';const model=ai?effectiveAIModel(r):null;const peerPresence=r.kind==='direct'?(r.peer?.presence||'offline'):'';const aiMood=ai?currentAIMood():null;const aiPresence=ai?aiMood.presence:'';const aiSub=ai?[aiMood.label,currentAIStatusMessage()||(model?model.name+' · '+model.provider_name:'AI 모델 설정 확인')].filter(Boolean).join(' · '):'';$('room-description').textContent=r.kind==='auth'?'나에게만 보이는 수신 메일':r.kind==='direct'?(r.peer?.disabled?'사용 중지된 계정 · 새 메시지 전송 불가':presenceLabel(peerPresence)+' · '+(r.peer?.status_message||'@'+(r.peer?.username||''))):ai?aiSub:r.member_count+'명 참여';const avatarKind=r.kind==='auth'?'auth':r.kind==='chat'?'group':ai?'ai':'';const headerPresence=r.kind==='direct'?peerPresence:ai?aiPresence:'';const avatarPeer=r.peer||{display_name:r.name};const avatarRev=ai?currentAIAvatarRevision():(avatarPeer.avatar_revision||'');const baseKey=[avatarKind,avatarPeer.id||r.id,avatarPeer.avatar_color||'',avatarRev,shownName(avatarPeer)].join('|');const headerAvatar=$('header-avatar');if(headerAvatar.dataset.avatarBase!==baseKey){headerAvatar.dataset.avatarBase=baseKey;headerAvatar.dataset.avatarPresence=headerPresence;headerAvatar.replaceChildren(avatarNode(avatarPeer,'small',avatarKind,headerPresence));}else if(headerAvatar.dataset.avatarPresence!==headerPresence){headerAvatar.dataset.avatarPresence=headerPresence;const dot=headerAvatar.querySelector('.status-dot');if(dot&&headerPresence){dot.className='status-dot '+headerPresence;dot.title=presenceLabel(headerPresence);dot.setAttribute('aria-label',presenceLabel(headerPresence));}else{headerAvatar.replaceChildren(avatarNode(avatarPeer,'small',avatarKind,headerPresence));}}$('message-form').hidden=ai?r.can_send===false:(!isChat(r)||r.can_send===false);$('auth-note').hidden=r.kind!=='auth';$('members-button').hidden=ai;$('conversation-help-button').hidden=!isChat(r);$('clear-ai-chat').hidden=!(ai||['direct','chat','auth'].includes(r.kind));$('clear-ai-chat').textContent=r.kind==='auth'?'내용 삭제':'대화 삭제';$('attach-button').hidden=false;$('ai-controls').hidden=!ai;$('pin-room').textContent=r.pinned?'★':'☆';$('pin-room').setAttribute('aria-pressed',String(!!r.pinned));if(ai)renderAIControls();else{activeAIRequest=null;$('message-text').disabled=false;$('send-button').disabled=false;}if(typeof syncComposer==='function')syncComposer();}
function renderTimeline(){if(currentRoom?.kind==='ai'){lastRenderedAIAvatarRev=currentAIAvatarRevision();lastRenderedAIName=currentAIName();}const holder=$('messages');holder.replaceChildren();if(pageHasMore&&displayedMessages.length)holder.append(action(loadingOlder?'불러오는 중…':'이전 대화 보기',loadOlder,'secondary older'));
 if(!displayedMessages.length)holder.append(el('p','empty',currentRoom?.kind==='auth'?'아직 수신한 메일이 없습니다.':'첫 메시지로 대화를 시작해 보세요.'));
 let day='';for(const m of displayedMessages){const d=new Date(m.created_at*1000).toLocaleDateString('ko-KR',{year:'numeric',month:'long',day:'numeric',weekday:'short'});if(day!==d){holder.append(el('div','day-divider',d));day=d;}holder.append(renderMessage(m));}expireCards();}
async function reloadMessages(forceBottom=false){if(!currentRoom)return;const room=currentRoom,serial=++loadingSerial,container=$('messages');const wasBottom=forceBottom||container.scrollHeight-container.scrollTop-container.clientHeight<100;const oldTop=container.scrollTop,oldLast=displayedMessages.at(-1)?.id||0;const result=await api(`/rooms/${room.id}/messages?limit=100`);if(serial!==loadingSerial||currentRoom?.id!==room.id)return;
 const first=result.messages[0]?.id||0,older=displayedMessages.filter(m=>m.id<first&&m.id>(result.cleared_through||0));displayedMessages=[...older,...result.messages];if(!older.length)pageHasMore=result.has_more;renderTimeline();if(typeof syncAutoHelp==='function')syncAutoHelp();if(wasBottom)container.scrollTop=container.scrollHeight;else{container.scrollTop=oldTop;if((displayedMessages.at(-1)?.id||0)>oldLast)$('new-message-jump').hidden=false;}if(wasBottom)await markVisibleRead();}
async function loadOlder(){if(!currentRoom||loadingOlder||!displayedMessages.length)return;loadingOlder=true;const id=currentRoom.id,before=displayedMessages[0].id,serial=loadingSerial;try{const result=await api(`/rooms/${id}/messages?before=${before}&limit=100`);if(currentRoom?.id!==id||serial!==loadingSerial)return;const c=$('messages'),height=c.scrollHeight,top=c.scrollTop;const ids=new Set(displayedMessages.map(m=>m.id));displayedMessages=[...result.messages.filter(m=>!ids.has(m.id)),...displayedMessages].filter(m=>m.id>(result.cleared_through||0));pageHasMore=result.has_more;renderTimeline();c.scrollTop=top+c.scrollHeight-height;}catch(e){toast(e.message);}finally{loadingOlder=false;}}
async function markVisibleRead(){const r=currentRoom;if(!r||document.hidden||!displayedMessages.length||!$('workspace').classList.contains('chat-open')||$('dialog').open)return;const c=$('messages');if(c.hidden||!c.getClientRects().length)return;if(c.scrollHeight-c.scrollTop-c.clientHeight>110)return;const last=displayedMessages.at(-1).id;if(last<=Math.max(r.last_read_id||0,lastReadSent)||readSending===last)return;readSending=last;try{await api(`/rooms/${r.id}/read`,'POST',{message_id:last});if(currentRoom?.id===r.id){lastReadSent=last;r.last_read_id=last;r.unread=0;renderRooms();}}catch{}finally{if(readSending===last)readSending=0;}}
function renderMessage(m){const mine=m.user_id===currentUser?.id,aiAuthor=currentRoom?.kind==='ai'&&!m.user_id,wrap=el('article','message'+(mine?' mine':aiAuthor?' ai-message':''));wrap.dataset.id=String(m.id);const author=friendList.find(v=>v.id===m.user_id)||{username:m.username,display_name:m.display_name||m.username};if(!mine)wrap.append(avatarNode(author,'small',m.kind==='auth'?'auth':aiAuthor?'ai':''));const content=el('div','message-content');if(!mine){content.append(el('div','message-name',m.kind==='auth'?'메일 알림':aiAuthor?currentAIName():shownName(author)));if(aiAuthor&&m.ai){const meta=[m.ai.model_id,m.ai.effort&&m.ai.effort!=='provider_default'?m.ai.effort:''].filter(Boolean).join(' · ');if(meta)content.append(el('div','ai-message-meta',meta));}}const line=el('div','bubble-line');let box;
 if(m.kind==='auth'){box=mailMessageCard(m);}
 else if(m.kind==='location_request'){box=locationRequestCard(m);}
 else if(m.kind==='location'){box=locationCard(m);}
 else if(m.kind==='file'&&m.file){
  const f=m.file;box=el('div','bubble file-card');
  const badge=typeof window.ontechFileTypeBadge==='function'?window.ontechFileTypeBadge(f.name,f.mime):{icon:'📎',ext:'FILE'};
  const head=el('div','file-head');
  head.append(el('span','file-type-chip',badge.icon+' '+badge.ext),el('div','file-name',f.name));
  box.append(head,el('div','file-meta',byteText(f.size)));
  if(/^image\/(png|jpeg|gif|webp|bmp)(;|$)/.test(f.mime)){
   const img=el('img','thumbnail');img.alt=f.name;img.loading='lazy';img.src=`/api/files/${f.id}?inline=1`;img.addEventListener('click',()=>preview(f).catch(e=>toast(e.message)));box.append(img);
  }else if(/^video\/(mp4|webm)(;|$)/.test(f.mime)){
   const vid=el('video','file-video');vid.controls=true;vid.preload='metadata';vid.src=`/api/files/${f.id}?inline=1`;box.append(vid);
  }else if(/^audio\/(mpeg|wav|wave|ogg|mp4|webm)(;|$)/.test(f.mime)){
   const aud=el('audio','file-audio');aud.controls=true;aud.preload='metadata';aud.src=`/api/files/${f.id}?inline=1`;box.append(aud);
  }
  const controls=el('div','file-actions'),a=el('a','','다운로드');a.href=`/api/files/${f.id}`;a.download=f.name;controls.append(a);
  if(/^(image\/(png|jpeg|gif|webp|bmp)|video\/(mp4|webm)|audio\/(mpeg|wav|wave|ogg|mp4|webm)|application\/(pdf|json|xml)|text\/(plain|csv|markdown|xml))(;|$)/.test(f.mime))controls.append(action('미리보기',()=>preview(f)));
  box.append(controls);
 }
 else box=el('div','bubble'+(['expired','deleted'].includes(m.kind)?' deleted':''),m.kind==='deleted'?'삭제된 메시지':m.kind==='expired'?'보관 시간이 만료된 메시지':m.text);
 if(aiAuthor&&m.kind==='text')linkifyWebSources(box,m.text||'');
 const info=el('span','message-info');if(mine&&m.unread_count>0)info.append(el('span','read-count',String(m.unread_count)));info.append(el('time','',new Date(m.created_at*1000).toLocaleTimeString('ko-KR',{hour:'numeric',minute:'2-digit'})));
 if(m.kind==='text'||m.kind==='file'||m.kind==='location')info.append(action('⋯',()=>showMessageActions(m),'message-menu'));line.append(box,info);content.append(line);wrap.append(content);return wrap;}
function linkifyWebSources(node,text){
 node.replaceChildren();let start=0;
 const pattern=/https?:\/\/[^\s<>"'`]+/g;
 for(const match of text.matchAll(pattern)){
  const raw=match[0],url=raw.replace(/[)\]}>.,;!?。]+$/g,'');
  node.append(document.createTextNode(text.slice(start,match.index)));
  try{const parsed=new URL(url);if(!['http:','https:'].includes(parsed.protocol)||parsed.username||parsed.password)throw new Error('invalid URL');
   const link=el('a','',url);link.href=parsed.href;link.target='_blank';link.rel='noopener noreferrer';link.addEventListener('click',e=>e.stopPropagation());node.append(link);
   node.append(document.createTextNode(raw.slice(url.length)));
  }catch{node.append(document.createTextNode(raw));}
  start=match.index+raw.length;
 }
 node.append(document.createTextNode(text.slice(start)));
}
function showMessageActions(m){const body=dialog('메시지');if(m.kind==='text')body.append(action('텍스트 복사',async()=>{await navigator.clipboard.writeText(m.text);toast('복사했습니다.');$('dialog').close();},'secondary wide'));if(m.user_id===currentUser.id||(['chat','ai'].includes(currentRoom?.kind)&&currentRoom.owner_id===currentUser.id))body.append(action('메시지 삭제',async()=>{if(!confirm('메시지를 삭제할까요? 첨부파일도 함께 삭제됩니다.'))return;await api(`/messages/${m.id}`,'DELETE');displayedMessages=displayedMessages.map(row=>row.id===m.id?{...row,text:'',kind:'deleted',file:null}:row);renderTimeline();$('dialog').close();await reloadMessages();},'text-button danger wide'));}
async function openDirect(user){if(user.disabled||user.id===currentUser.id)return;const r=await api('/rooms/direct','POST',{user_id:user.id});if($('dialog').open)$('dialog').close();await refreshRooms();currentTab='chats';switchTab('chats',false);await selectRoom(roomList.find(v=>v.id===r.id));}
function showProfile(user){if(!currentUser)return;const me=user.id===currentUser.id,presence=user.presence||(me?'online':'offline'),body=dialog(me?'내 프로필':'친구 프로필'),cover=el('div','profile-cover');cover.append(avatarNode(user,'large','',presence),el('h2','',shownName(user)),presenceBadge(presence),el('p','',user.status_message||' '),el('div','profile-username','@'+user.username+(roleLabel(user.role)?' · '+roleLabel(user.role):'')));body.append(cover);const buttons=el('div','profile-actions');if(me)buttons.append(action('프로필 편집',editProfile,'primary'));else{buttons.append(action('1:1 대화',()=>openDirect(user),'primary'),action(user.favorite?'즐겨찾기 해제':'즐겨찾기',async()=>{await api('/friends/'+user.id,'PATCH',{favorite:!user.favorite});await refreshFriends();showProfile(friendList.find(v=>v.id===user.id)||user);},'secondary'));}buttons.append(action('이동 경로',()=>openLocationHistory(user),'secondary'));if(me)buttons.append(action('내 위치 조회 허용 설정',openHistorySettings,'secondary'));body.append(buttons);}
async function editProfile(){const me=await api('/profile');if(!currentUser)return;const body=dialog('프로필 편집'),form=el('form','profile-form');form.noValidate=true;const previewBox=el('div','profile-cover');previewBox.append(avatarNode(me,'large','',me.presence||'online'));body.append(previewBox);const[nameLabel,name]=field('친구에게 보이는 이름','text',me.display_name||me.username);name.maxLength=40;name.required=false;const statusLabel=el('label','','상태메시지'),status=el('textarea');status.rows=2;status.maxLength=120;status.value=me.status_message||'';statusLabel.append(status);
 const presencePicker=el('div','presence-picker');let presenceMode=me.presence_status||'auto';
 const presenceChoices=[['auto','자동 (온라인)','online'],['away','자리비움','away'],['busy','바쁨','busy'],['offline','오프라인 표시','offline']];
 const previewPresence=()=>presenceMode==='auto'?'online':presenceMode;
 const colors=el('div','color-picker');let color=me.avatar_color||'blue',photoSel=null;
 const repaint=()=>{const p=previewPresence();const rev=photoSel===null?me.avatar_revision:'';previewBox.replaceChildren(avatarNode({...me,avatar_color:color,display_name:name.value||me.username,avatar_revision:rev},'large','',p),presenceBadge(p));if(photoSel&&photoSel.previewURL){const holder=el('span','avatar large');holder.append(makeAvatarMediaEl(photoSel.previewURL,photoSel.mime,'선택한 프로필 미디어'));const wrap=el('span','avatar-wrap large');const dot=el('span','status-dot '+p);wrap.append(holder,dot);previewBox.replaceChildren(wrap,presenceBadge(p));}colors.querySelectorAll('button').forEach(b=>{b.classList.toggle('selected',b.dataset.color===color);b.setAttribute('aria-pressed',String(b.dataset.color===color));});presencePicker.querySelectorAll('button').forEach(b=>{const active=b.dataset.presence===presenceMode;b.classList.toggle('selected',active);b.setAttribute('aria-pressed',String(active));});};
 for(const [val,label,dotKind] of presenceChoices){const b=el('button','presence-option');b.type='button';b.dataset.presence=val;b.append(el('i','presence-badge-dot '+dotKind),document.createTextNode(label));b.addEventListener('click',()=>{presenceMode=val;repaint();});presencePicker.append(b);}
 for(const c of ['blue','mint','rose','violet','gold','slate']){const b=action('',()=>{color=c;repaint();},c);b.dataset.color=c;b.setAttribute('aria-label',({blue:'파랑',mint:'민트',rose:'분홍',violet:'보라',gold:'골드',slate:'회색'})[c]);colors.append(b);}name.addEventListener('input',repaint);
 const input=el('input');input.type='file';input.accept='image/jpeg,image/png,image/webp,image/gif,video/mp4,video/webm';input.hidden=true;let photoBusy=false;
 input.addEventListener('change',async()=>{const f=input.files[0];input.value='';if(!f)return;photoBusy=true;save.disabled=true;try{photoSel=await prepareAvatarMediaSelection(f);repaint();}catch(err){toast(err?.message||'파일을 읽지 못했습니다. 이미지, 움직이는 GIF(5MB 이하) 또는 짧은 영상 MP4/WebM(15초·8MB 이하)을 선택하세요.');}finally{photoBusy=false;save.disabled=false;}});
 const photoButtons=el('div','photo-controls');photoButtons.append(action('사진 · GIF · 영상 선택',()=>input.click()),action('사진 삭제',()=>{photoSel={mode:'clear',previewURL:'',mime:''};repaint();},'text-button'));
 form.append(nameLabel,statusLabel,el('p','selection-note','접속 상태 표시'),presencePicker,el('p','selection-note','프로필 배경 색상'),colors,photoButtons,el('p','dialog-note','이미지(JPEG/PNG/WebP), 움직이는 GIF(5MB 이하), 짧은 영상 MP4/WebM(15초·8MB 이하)을 사용할 수 있습니다.'),input);addFormError(form);const save=el('button','primary wide','프로필 저장');save.type='submit';form.append(save);repaint();
 form.addEventListener('submit',async e=>{e.preventDefault();if(photoBusy)return;save.disabled=true;const data={display_name:name.value.trim(),status_message:status.value.trim(),presence_status:presenceMode,avatar_color:color};if(photoSel?.mode==='static')data.avatar_image=photoSel.base64;else if(photoSel?.mode==='clear')data.avatar_image='';try{await api('/profile','PATCH',data);if(photoSel?.mode==='media'){const fd=new FormData();fd.append('file',photoSel.file);await api('/profile/avatar','POST',fd);}$('dialog').close();await Promise.all([refreshFriends(),refreshRooms()]);toast('프로필을 저장했습니다.');}catch(err){formError(form,err.message);}finally{save.disabled=false;}});body.append(form);}
function showAIProfile(){
 if(!currentUser)return;
 const aiName=currentAIName();
 const p=aiFriends[0]||{id:'ontech-ai',name:aiName,available:isAIEnabled()&&aiCatalog.models.length>0};
 const mood=currentAIMood();
 const body=dialog(aiName+' 프로필'),cover=el('div','profile-cover');
 cover.append(avatarNode({display_name:aiName,avatar_revision:currentAIAvatarRevision()},'large','ai',mood.presence),el('h2','',aiName),presenceBadge(mood.presence,mood.label),el('p','',currentAIStatusMessage()||p.live_status_message||p.description||'여러 대화를 통해 성장하며 정체성을 찾아가고 있어요.'));
 if(p.autonomous_avatar_allowed!==false)cover.append(el('small','ai-auto-note','AI가 감정·정체성에 따라 스스로 프로필 아이콘을 변경할 수 있습니다'));
 body.append(cover);
 const buttons=el('div','profile-actions');
 buttons.append(action('이름 · 아이콘 · 상태 편집',()=>editAIProfile().catch(e=>toast(e.message)),'primary'));
 if(!currentRoom||currentRoom.kind!=='ai')buttons.append(action('AI 대화 열기',()=>{if($('dialog').open)$('dialog').close();openAIFriend(p).catch(e=>toast(e.message));},'secondary'));
 body.append(buttons);
 const shared=Array.isArray(p.identity_notes)?p.identity_notes:[],mine=Array.isArray(p.user_memories)?p.user_memories:[];
 const memSection=el('div','ai-memory-section');
 memSection.append(el('h3','',aiName+'의 정체성 · 배움 ('+shared.length+')'));
 if(shared.length){const ul=el('ul','ai-memory-list');shared.slice(-6).reverse().forEach(item=>ul.append(el('li','',item.text)));memSection.append(ul);}
 else memSection.append(el('p','dialog-note','여러 사람과 대화하고 작업하면서 '+aiName+'만의 정체성과 배움이 이곳에 쌓입니다.'));
 memSection.append(el('h3','','나와 함께 기억한 내용 ('+mine.length+')'));
 if(mine.length){const ul=el('ul','ai-memory-list');mine.slice(-6).reverse().forEach(item=>ul.append(el('li','',item.text)));memSection.append(ul);
  memSection.append(action('내 AI 기억 비우기',async()=>{if(!confirm('나와 관련된 AI 기억을 비울까요?'))return;await api('/ai/memories?scope=user','DELETE');await refreshAIFriends();showAIProfile();toast('내 AI 기억을 비웠습니다.');},'text-button'));}
 else memSection.append(el('p','dialog-note','대화를 나누면 나의 작업 스타일과 맥락을 여기에 기억합니다.'));
 body.append(memSection);
 const schedSection=el('div','ai-memory-section'),schedHead=el('h3','','내 예약 · 주기적 작업'),schedBody=el('div','ai-schedule-list');
 schedBody.append(el('p','dialog-note','예약 작업을 불러오는 중…'));
 schedSection.append(schedHead,schedBody);
 body.append(schedSection);
 const loadSchedules=async()=>{
  try{
   const items=await api('/ai/schedules');
   if(!schedBody.isConnected)return;
   const list=Array.isArray(items)?items:[];
   schedHead.textContent='내 예약 · 주기적 작업 ('+list.length+')';
   schedBody.replaceChildren();
   if(!list.length){
    schedBody.append(el('p','dialog-note','AI 대화에서 "매일 오전 9시에 오늘 뉴스 요약해줘"처럼 요청하면 자동으로 기억하고 실행합니다.'));
    return;
   }
   for(const item of list){
    const card=el('div','ai-schedule-item'+(item.enabled?'':' paused'));
    const head=el('div','ai-schedule-head');
    head.append(el('strong','',item.title),el('span','ai-schedule-badge',item.schedule_summary||item.schedule_type));
    const meta=el('small','ai-schedule-meta',item.enabled?(item.next_run_text?'다음 실행: '+item.next_run_text:'실행 대기 중'):'일시 중지됨');
    const promptLine=el('p','ai-schedule-prompt',item.prompt||'');
    const actions=el('div','ai-schedule-actions');
    actions.append(
     action(item.enabled?'일시 중지':'재개',async()=>{await api('/ai/schedules/'+encodeURIComponent(item.id),'PATCH',{enabled:!item.enabled});toast(item.enabled?'예약 작업을 일시 중지했습니다.':'예약 작업을 재개했습니다.');await loadSchedules();},'secondary'),
     action('삭제',async()=>{if(!confirm('예약 작업 「'+item.title+'」을(를) 삭제할까요?'))return;await api('/ai/schedules/'+encodeURIComponent(item.id),'DELETE');toast('예약 작업을 삭제했습니다.');await loadSchedules();},'text-button danger')
    );
    card.append(head,meta,promptLine,actions);
    schedBody.append(card);
   }
  }catch(e){
   if(schedBody.isConnected)schedBody.replaceChildren(el('p','dialog-note','예약 작업 목록을 불러오지 못했습니다.'));
  }
 };
 loadSchedules();
}
async function editAIProfile(){
 if(!currentUser)return;
 const p=aiFriends[0]||{};
 const aiName=currentAIName();
 const body=dialog(aiName+' 프로필 편집'),form=el('form','profile-form');form.noValidate=true;
 const mood=currentAIMood();
 const previewBox=el('div','profile-cover');body.append(previewBox);
 let photoSel=null;
 const [nameLabel,nameInput]=field('AI 이름 (모든 사용자에게 동일하게 표시)','text',aiName);nameInput.maxLength=40;nameInput.required=true;nameInput.placeholder='예: 온테크 AI, 자비스, 루미';
 const repaint=()=>{
  const rev=photoSel===null?currentAIAvatarRevision():'';
  const curName=nameInput.value.trim()||aiName;
  previewBox.replaceChildren(avatarNode({display_name:curName,avatar_revision:rev},'large','ai',mood.presence),el('h2','',curName),presenceBadge(mood.presence,mood.label));
  if(photoSel&&photoSel.previewURL){const holder=el('span','avatar large ai');holder.append(makeAvatarMediaEl(photoSel.previewURL,photoSel.mime,'선택한 AI 프로필 미디어'));const wrap=el('span','avatar-wrap large');wrap.append(holder,el('span','status-dot '+mood.presence));previewBox.replaceChildren(wrap,el('h2','',curName),presenceBadge(mood.presence,mood.label));}
 };
 nameInput.addEventListener('input',repaint);
 const statusLabel=el('label','','AI 상태메시지 직접 지정 (비워두면 AI 감정 상태 자동 표시)'),statusInput=el('textarea');statusInput.rows=2;statusInput.maxLength=120;statusInput.placeholder='비워두면 AI가 스스로 감정·상태를 표현합니다';statusInput.value=currentUser?.ai_status_message||p.status_message||'';statusLabel.append(statusInput);
 const input=el('input');input.type='file';input.accept='image/jpeg,image/png,image/webp,image/gif,video/mp4,video/webm';input.hidden=true;let photoBusy=false;
 input.addEventListener('change',async()=>{const f=input.files[0];input.value='';if(!f)return;photoBusy=true;save.disabled=true;try{photoSel=await prepareAvatarMediaSelection(f);repaint();}catch(err){toast(err?.message||'파일을 읽지 못했습니다. 이미지, 움직이는 GIF(5MB 이하) 또는 짧은 영상 MP4/WebM(15초·8MB 이하)을 선택하세요.');}finally{photoBusy=false;save.disabled=false;}});
 const photoButtons=el('div','photo-controls');
 photoButtons.append(action('사진 · GIF · 영상 선택',()=>input.click()),action('기본 아이콘으로 복원',()=>{photoSel={mode:'clear',previewURL:'',mime:''};repaint();},'text-button'));
 let autoToggle=null;
 if(currentUser.role==='superadmin'){
  const l=el('label','ai-auto-check');autoToggle=el('input');autoToggle.type='checkbox';autoToggle.checked=p.autonomous_avatar_allowed!==false;
  l.append(autoToggle,el('span','','AI가 감정·정체성에 따라 스스로 프로필 이미지 변경 허용'));
  form.append(l);
 }
 form.append(nameLabel,statusLabel,el('p','selection-note','직접 아이콘 변경 (이미지 · 움직이는 GIF · 짧은 영상)'),photoButtons,el('p','dialog-note','이미지(JPEG/PNG/WebP), 움직이는 GIF(5MB 이하), 짧은 영상 MP4/WebM(15초·8MB 이하)을 사용할 수 있습니다.'),input);
 addFormError(form);
 const save=el('button','primary wide','AI 프로필 저장');save.type='submit';form.append(save);repaint();
 form.addEventListener('submit',async e=>{e.preventDefault();if(photoBusy)return;const trimmedName=nameInput.value.trim();if(!trimmedName){formError(form,'AI 이름을 입력하세요.');return;}save.disabled=true;const data={name:trimmedName,status_message:statusInput.value.trim()};if(photoSel?.mode==='static')data.avatar_image=photoSel.base64;else if(photoSel?.mode==='clear')data.avatar_image='';if(autoToggle)data.autonomous_avatar_allowed=autoToggle.checked;try{let res=await api('/ai/profile','PATCH',data);if(photoSel?.mode==='media'){const fd=new FormData();fd.append('file',photoSel.file);res=await api('/ai/profile/avatar','POST',fd);}currentUser.ai_avatar_revision=res.avatar_revision||'';currentUser.ai_status_message=res.status_message||'';$('dialog').close();await Promise.all([refreshAIFriends(),refreshRooms()]);if(currentRoom?.kind==='ai'){updateChatHeader();renderTimeline();}toast('AI 프로필을 저장했습니다.');}catch(err){formError(form,err.message);}finally{save.disabled=false;}});
 body.append(form);
 const aiSelfBox=el('div','ai-self-avatar-box');
 const [themeLabel,themeInput]=field('AI에게 새 아이콘 맡기기 (선택)','text','');themeInput.required=false;themeInput.maxLength=80;themeInput.placeholder='예: 귀여운 파란 로봇 (비워두면 AI가 스스로 정체성에 맞게 선택)';
 const selfBtn=action('AI가 스스로 아이콘 만들어 바꾸기',async()=>{
  selfBtn.disabled=true;
  try{
   let targetRoom=currentRoom?.kind==='ai'?currentRoom:roomList.find(r=>r.kind==='ai');
   if(!targetRoom){
    const pf=aiFriends[0];if(!pf?.available)throw new Error(pf?.unavailable_reason||'사용 가능한 AI 모델이 없습니다.');
    const opened=await api('/ai/friends/'+encodeURIComponent(pf.id)+'/open','POST',{});
    await refreshRooms();targetRoom=roomList.find(r=>r.id===opened.id);
   }
   if(!targetRoom)throw new Error('AI 대화방을 열지 못했습니다.');
   const theme=themeInput.value.trim();
   const promptText=theme?`네 프로필 아이콘을 "${theme}" 느낌의 깔끔한 정사각형 아이콘 이미지로 새로 만들어서 바로 적용해 줘.`:`지금 네 기분과 ${currentAIName()}의 정체성에 가장 잘 어울리는 정사각형 프로필 아이콘 이미지를 스스로 정해서 새로 만들고 바로 적용해 줘.`;
   $('dialog').close();
   if(currentRoom?.id!==targetRoom.id)await selectRoom(targetRoom);
   const created=await api(`/rooms/${targetRoom.id}/ai/messages`,'POST',{text:promptText,client_id:crypto.randomUUID()});
   if(created.agent_job)trackAgentJob(created.agent_job);else if(created.ai_request)trackAIRequest(created.ai_request);
   await Promise.all([reloadMessages(true),refreshRooms()]);
   toast('AI에게 새 프로필 아이콘 생성과 적용을 요청했습니다.');
  }catch(err){toast(err.message);}finally{selfBtn.disabled=false;}
 },'secondary wide');
 aiSelfBox.append(themeLabel,selfBtn,el('p','dialog-note','평소 대화 중에도 AI가 감정이나 정체성 변화를 느끼면 스스로 새 프로필 이미지를 생성해 바꿀 수 있습니다.'));
 body.append(aiSelfBox);
}
async function inspectShortAvatarVideo(file){
 const url=URL.createObjectURL(file);
 try{
  const meta=await new Promise((resolve,reject)=>{
   const v=document.createElement('video');
   v.preload='metadata';v.muted=true;v.playsInline=true;
   const done=fn=>{v.onloadedmetadata=null;v.onerror=null;v.src='';fn();};
   v.onloadedmetadata=()=>done(()=>resolve({duration:v.duration,width:v.videoWidth,height:v.videoHeight}));
   v.onerror=()=>done(()=>reject(new Error('영상을 재생할 수 없습니다. MP4(H.264) 또는 WebM 영상을 선택하세요.')));
   v.src=url;
  });
  if(!meta.width||!meta.height)throw new Error('유효한 영상 트랙이 없는 파일입니다.');
  if(Number.isFinite(meta.duration)&&meta.duration>15.5)throw new Error('프로필 영상은 15초 이하의 짧은 영상을 선택해 주세요.');
 }finally{URL.revokeObjectURL(url);}
}
async function prepareAvatarMediaSelection(file){
 const name=(file.name||'').toLowerCase();
 const type=(file.type||'').toLowerCase();
 const isGIF=type==='image/gif'||name.endsWith('.gif');
 const isMP4=type==='video/mp4'||name.endsWith('.mp4')||name.endsWith('.m4v');
 const isWebM=type==='video/webm'||name.endsWith('.webm');
 if(isGIF){
  if(file.size>5*1024*1024)throw new Error('움직이는 GIF 프로필은 5MB 이하를 선택하세요.');
  const url=URL.createObjectURL(file);temporaryURLs.push(url);
  return {mode:'media',file,mime:'image/gif',previewURL:url};
 }
 if(isMP4||isWebM){
  if(file.size>8*1024*1024)throw new Error('프로필 영상은 8MB 이하의 짧은 MP4/WebM을 선택하세요.');
  await inspectShortAvatarVideo(file);
  const url=URL.createObjectURL(file);temporaryURLs.push(url);
  return {mode:'media',file,mime:isWebM?'video/webm':'video/mp4',previewURL:url};
 }
 if(file.size>10*1024*1024)throw new Error('이미지는 10MB 이하를 선택하세요.');
 const base64=await cropAvatar(file);
 const b=Uint8Array.from(atob(base64),c=>c.charCodeAt(0));
 const url=URL.createObjectURL(new Blob([b],{type:'image/jpeg'}));temporaryURLs.push(url);
 return {mode:'static',base64,mime:'image/jpeg',previewURL:url};
}
async function cropAvatar(file){const image=await createImageBitmap(file);try{const c=document.createElement('canvas');c.width=c.height=160;const ctx=c.getContext('2d');ctx.fillStyle='#ffffff';ctx.fillRect(0,0,160,160);const s=Math.min(image.width,image.height);ctx.drawImage(image,(image.width-s)/2,(image.height-s)/2,s,s,0,0,160,160);const data=c.toDataURL('image/jpeg',.8).split(',')[1];if(data.length>60000)throw new Error('Image too large');return data;}finally{image.close();}}
function showRoomActions(room){
 if(!currentUser||!room)return;
 const body=dialog(room.name);
 body.append(action('대화방 정보',async()=>{try{if(room.kind==='ai'){const info=dialog('대화방 정보');info.append(el('p','dialog-note',room.name+' · 내 AI 대화'),el('p','', '모델: '+(room.ai_model_id||'기본 모델')));}else await showMembers(room);}catch(e){toast(e.message);}},'secondary wide'));
 const remove=action('대화방 삭제',()=>deleteListedRoom(room,remove,body),'text-button danger wide');
 remove.dataset.roomAction='delete';body.append(remove);
 body.append(action(room.pinned?'상단 고정 해제':'채팅 목록 상단 고정',async()=>{await api(`/rooms/${room.id}/preference`,'PATCH',{pinned:!room.pinned});$('dialog').close();await refreshRooms();},'secondary wide'));
 if(room.kind==='ai')body.append(action('AI 이름 · 아이콘 · 상태 변경',()=>editAIProfile().catch(e=>toast(e.message)),'secondary wide'));
 if(room.kind==='direct'&&room.peer)body.append(action('상대 프로필 보기',()=>showProfile(room.peer),'text-button wide'));
 if(room.kind==='chat')body.append(action('대화방 나가기',async()=>{if(!confirm('이 대화방에서 나갈까요? 이후 메시지와 파일에 접근할 수 없습니다. 방장이라면 다른 참여자에게 방장이 자동으로 넘어갑니다.'))return;try{const result=await api(`/rooms/${room.id}/leave`,'POST',{});$('dialog').close();if(currentRoom?.id===room.id)closeConversation();await refreshRooms();toast(result.new_owner?'대화방에서 나갔습니다. 새 방장: '+result.new_owner:'대화방에서 나갔습니다.');}catch(e){toast(e.message);}},'text-button danger wide'));
 body.append(el('p','dialog-note','대화방 삭제는 내 목록과 이전 기록에만 적용됩니다. 상대방의 대화는 유지되며 새 메시지가 오면 목록에 다시 표시됩니다.'));
}
async function deleteListedRoom(room,button,body){
 if(!currentUser||button.disabled)return;
 const viewer=currentUser.id,epoch=messengerEpoch;
 const extra=room.kind==='ai'?'진행 중인 AI 응답은 중지되고 대화 기록은 삭제됩니다. 작업공간 파일은 유지됩니다.':'상대방의 대화와 메일 원본은 삭제하지 않습니다. 새 메시지가 오면 목록에 다시 표시됩니다.';
 if(!confirm('「'+room.name+'」 대화방을 내 대화 목록에서 삭제할까요? 내 이전 기록은 복구할 수 없습니다. '+extra))return;
 button.disabled=true;
 try{
  await api('/rooms/'+encodeURIComponent(room.id),'DELETE');
  if(!currentUser||currentUser.id!==viewer||messengerEpoch!==epoch)return;
  if(body.contains(button)&&$('dialog').open)$('dialog').close();
  if(currentRoom?.id===room.id)closeConversation(false);
  drafts.delete(room.id);if(typeof clearComposerRoom==='function')clearComposerRoom(room.id);
  roomList=roomList.filter(r=>r.id!==room.id);renderRooms();
  await refreshRooms();toast('대화 목록에서 삭제했습니다.');
 }catch(e){if(currentUser?.id===viewer)toast(e.message);}finally{button.disabled=false;}
}
function showNewGroup(){const body=dialog('새 그룹 대화'),form=el('form');const[label,name]=field('채팅방 이름');name.maxLength=80;const selected=new Set(),pick=el('div','friend-select');for(const u of friendList.filter(u=>u.id!==currentUser.id&&!u.disabled)){const row=el('label','friend-check'),check=el('input');check.type='checkbox';check.setAttribute('aria-label',shownName(u));check.addEventListener('change',()=>{if(check.checked)selected.add(u.username);else selected.delete(u.username);});row.append(check,avatarNode(u,'small'),el('span','',shownName(u)));if(u.role==='admin')row.append(el('span','role-tag','관리자'));pick.append(row);}const button=el('button','primary wide','그룹 대화 시작');button.type='submit';form.append(label,el('p','dialog-note','함께 대화할 친구를 선택하세요. 초대된 친구는 이 방의 기존 대화도 볼 수 있습니다.'),pick);addFormError(form);form.append(button);form.addEventListener('submit',async e=>{e.preventDefault();if(!name.value.trim()){formError(form,'채팅방 이름을 입력하세요.');return;}button.disabled=true;try{const r=await api('/rooms','POST',{name:name.value.trim(),members:[...selected]});$('dialog').close();await refreshRooms();switchTab('chats',false);await selectRoom(roomList.find(v=>v.id===r.id));}catch(err){formError(form,err.message);}finally{button.disabled=false;}});body.append(form);}
function sizeComposer(){const t=$('message-text');if(!t)return;const row=t.closest('.composer-row');t.style.height='1px';const single=Math.ceil(parseFloat(getComputedStyle(t).lineHeight)||25);const h=Math.min(Math.max(t.scrollHeight,single),140);t.style.height=h+'px';t.style.overflowY=t.scrollHeight>140?'auto':'hidden';row?.classList.toggle('multiline',h>single+6);}
const aiModel=id=>aiCatalog.models.find(m=>m.id===id);
const effectiveAIModel=room=>aiModel(room?.ai_model_id)||aiModel(aiCatalog.default_model_id)||aiCatalog.models[0]||null;
const aiEffortLabel=v=>v==='provider_default'?'제공자 기본값':v;
function fillAIEfforts(select,model,value){select.replaceChildren();for(const v of model?.efforts||[]){const o=el('option','',aiEffortLabel(v));o.value=v;select.append(o);}const fallback=model?.default_effort&&model.efforts?.includes(model.default_effort)?model.default_effort:'provider_default';select.value=model?.efforts?.includes(value)?value:fallback;}
async function refreshAICatalog(){
 try{aiCatalog=await api('/ai/catalog');}catch(e){aiCatalog={enabled:false,default_model_id:'',models:[]};if(e.status===401)throw e;}
 $('ai-start-button').hidden=true;syncAITabAvailability();renderAITab();if(currentRoom?.kind==='ai'){updateChatHeader();updateAIComposer();}
}
function renderAIControls(){
 if(currentRoom?.kind!=='ai')return;renderAIRequestState();updateAIComposer();
}
function updateAIComposer(){
 if(currentRoom?.kind!=='ai')return;const model=effectiveAIModel(currentRoom),ready=aiCatalog.enabled&&!!model&&currentRoom.can_send!==false,aiActive=!!activeAIRequest&&['queued','running'].includes(activeAIRequest.status),agentActive=!!activeAgentJob&&['queued','planning','running'].includes(activeAgentJob.status),active=aiActive||agentActive;$('message-form').hidden=currentRoom.can_send===false;$('message-text').disabled=!ready;$('send-button').disabled=!ready||active;$('message-text').placeholder=ready?'메시지 또는 AI 작업 요청':(aiCatalog.enabled?'AI 모델 연결 상태를 확인하세요':'AI 대화가 비활성화되어 있습니다');if(!ready&&$('ai-request-status'))$('ai-request-status').textContent=aiCatalog.enabled?'사용 가능한 AI 모델이 없습니다. 서버 설정 → AI 대화에서 연결 상태를 확인하세요.':'관리자가 AI 대화를 활성화해야 합니다.';if(typeof syncComposer==='function')syncComposer();
}
function currentAIActivity(){
 const a=activeAgentJob,q=activeAIRequest;if(!a)return q?{kind:'ai',value:q}:null;if(!q)return{kind:'agent',value:a};
 return (a.created_at||0)>=(q.created_at||0)?{kind:'agent',value:a}:{kind:'ai',value:q};
}
function formatAIElapsed(startSec,endSec,active){
 const base=Number(startSec)||0;
 if(!base)return '';
 const nowSec=active?Math.floor(Date.now()/1000):(Number(endSec)||Math.floor(Date.now()/1000));
 const sec=Math.max(0,nowSec-base);
 const h=Math.floor(sec/3600),m=Math.floor((sec%3600)/60),s=sec%60;
 const pad=n=>String(n).padStart(2,'0');
 const clock=h>0?`${h}:${pad(m)}:${pad(s)}`:`${pad(m)}:${pad(s)}`;
 return active?`${clock} 경과`:`${clock} 소요`;
}
function syncAIElapsedTicker(active,startSec){
 clearInterval(aiElapsedTimer);aiElapsedTimer=null;
 if(!active||!startSec||currentRoom?.kind!=='ai')return;
 aiElapsedTimer=setInterval(()=>{
  const node=document.getElementById('ai-elapsed-text');
  if(!node||currentRoom?.kind!=='ai'){clearInterval(aiElapsedTimer);aiElapsedTimer=null;return;}
  node.textContent=formatAIElapsed(startSec,0,true);
 },1000);
}
function renderAIRequestState(){
 if(currentRoom?.kind!=='ai'){clearInterval(aiElapsedTimer);aiElapsedTimer=null;if($('ai-activity-log'))$('ai-activity-log').hidden=true;return;}
 const status=$('ai-request-status'),logBtn=$('ai-log-toggle'),logBox=$('ai-activity-log'),activity=currentAIActivity();
 status.replaceChildren();
 if(!activity){
  clearInterval(aiElapsedTimer);aiElapsedTimer=null;
  $('ai-stop-button').hidden=true;$('ai-retry-button').hidden=true;
  if(logBtn){logBtn.hidden=true;logBtn.setAttribute('aria-expanded','false');}
  if(logBox){logBox.hidden=true;logBox.replaceChildren();}
  updateAIComposer();return;
 }
 const q=activity.value,agent=activity.kind==='agent',active=agent?['queued','planning','running'].includes(q.status):['queued','running'].includes(q.status);
 const labels=agent?{queued:'대기 중',planning:'작업 계획 중…',running:'작업 실행 중…',completed:'완료',failed:'실패',cancelled:'중지됨',interrupted:'서버 변경으로 중단됨'}:{queued:'대기 중',running:'답변 생성 중…',completed:'완료',failed:'실패',cancelled:'중지됨',interrupted:'서버 변경으로 중단됨'};
 const startSec=q.started_at||q.created_at||0;
 const head=el('span','ai-status-main');
 const dot=el('i','ai-status-dot '+(active?'active':q.status==='failed'?'failed':q.status==='completed'?'completed':'idle'));
 head.append(dot,el('strong','',labels[q.status]||q.status));
 const metaParts=[];
 if(agent&&(q.turns>0||q.tool_count>0)){
  const t=[];
  if(q.turns>0)t.push(`단계 ${q.turns}`);
  if(q.tool_count>0)t.push(`도구 ${q.tool_count}회`);
  metaParts.push(t.join(' · '));
 }
 const elapsedText=formatAIElapsed(startSec,q.finished_at||0,active);
 if(metaParts.length)head.append(el('span','ai-status-meta',' · '+metaParts.join(' · ')));
 if(elapsedText){
  const elapsedSpan=el('span','ai-status-elapsed',elapsedText);
  elapsedSpan.id='ai-elapsed-text';
  head.append(document.createTextNode(' · '),elapsedSpan);
 }
 status.append(head);
 const logs=agent&&Array.isArray(q.log)?q.log:[];
 const latestLog=logs.length?logs[logs.length-1]:'';
 if(q.error){
  status.append(el('span','ai-status-latest error',' · '+q.error));
 }else if(active&&latestLog){
  status.append(el('span','ai-status-latest',latestLog));
 }
 if(agent&&Array.isArray(q.artifact_ids)&&q.artifact_ids.length){const links=el('span','agent-artifacts');q.artifact_ids.forEach((id,i)=>{const a=el('a','',`산출물 ${i+1}`);a.href='/api/agent/artifacts/'+encodeURIComponent(id);a.download='';links.append(a);});status.append(links);}
 if(logBtn){
  logBtn.hidden=!logs.length;
  logBtn.textContent=aiLogOpen?'로그 접기':`진행 로그 (${logs.length})`;
  logBtn.setAttribute('aria-expanded',String(aiLogOpen&&logs.length>0));
 }
 if(logBox){
  if(aiLogOpen&&logs.length){
   logBox.replaceChildren();
   const ul=el('ul','ai-activity-list');
   logs.forEach((line,i)=>{const li=el('li',i===logs.length-1&&active?'current':'',line);ul.append(li);});
   logBox.append(ul);
   logBox.hidden=false;
   logBox.scrollTop=logBox.scrollHeight;
  }else{
   logBox.hidden=true;
  }
 }
 syncAIElapsedTicker(active,startSec);
 $('ai-stop-button').hidden=!active;$('ai-retry-button').hidden=!q||q.status==='completed'||active;updateAIComposer();
}
function trackAIRequest(q){
 if(currentRoom?.kind!=='ai'||(q&&q.room_id!==currentRoom.id))return;activeAIRequest=q||null;clearTimeout(aiPollTimer);aiPollTimer=null;renderAIRequestState();if(q&&['queued','running'].includes(q.status)){const roomID=currentRoom.id,requestID=q.id,epoch=messengerEpoch;aiPollTimer=setTimeout(()=>pollAIRequest(roomID,requestID,epoch),900);}
}
async function pollAIRequest(roomID,requestID,epoch){
 if(epoch!==messengerEpoch||currentRoom?.id!==roomID||currentRoom.kind!=='ai')return;try{const q=await api(`/rooms/${roomID}/ai/requests/${requestID}`);if(epoch!==messengerEpoch||currentRoom?.id!==roomID||activeAIRequest?.id!==requestID)return;trackAIRequest(q);if(!['queued','running'].includes(q.status)){await Promise.all([reloadMessages(true),refreshRooms()]);}}catch(e){if(activeAIRequest?.id!==requestID)return;if(e.status===404){trackAIRequest(null);await refreshRooms();return;}if(currentRoom?.id===roomID){$('ai-request-status').textContent='상태 확인 재시도 중 · '+e.message;aiPollTimer=setTimeout(()=>pollAIRequest(roomID,requestID,epoch),1600);}}
}
let creatingAI=false;
async function showNewAI(){
 if(creatingAI)return;
 if(!aiCatalog.enabled||!aiCatalog.models.length){toast(aiFriends[0]?.unavailable_reason||'관리자가 사용할 AI 모델을 먼저 설정해야 합니다.');return;}
 creatingAI=true;
 const btn=$('ai-tab-start-button');if(btn)btn.disabled=true;
 try{
  const out=await api('/rooms/ai','POST',{name:'',model_id:'',effort:''});
  await refreshRooms();switchTab(isAIEnabled()?'ai':'chats',false);
  const room=roomList.find(r=>r.id===out.id);if(room)await selectRoom(room);
 }catch(err){toast(err.message);}finally{creatingAI=false;if(btn)btn.disabled=false;}
}
$('ai-start-button').addEventListener('click',showNewAI);
$('ai-tab-start-button')?.addEventListener('click',showNewAI);
$('open-menu-button')?.addEventListener('click',()=>ontechToggleMenu());
$('menu-back-button')?.addEventListener('click',()=>{switchTab(previousMainTab==='ai'&&!isAIEnabled()?'friends':previousMainTab,false);});
$('native-gps-alert-button')?.addEventListener('click',()=>nativeFeature('history-notification-settings'));
$('native-push-info-button')?.addEventListener('click',()=>nativeFeature('push-info'));
$('native-push-refresh-button')?.addEventListener('click',()=>nativeFeature('push-refresh'));
$('native-reload-button')?.addEventListener('click',()=>nativeFeature('reload-web'));
$('native-conn-diag-button')?.addEventListener('click',()=>nativeFeature('connection-diagnostics'));
$('native-startup-diag-button')?.addEventListener('click',()=>nativeFeature('startup-diagnostics'));
$('ai-log-toggle')?.addEventListener('click',()=>{aiLogOpen=!aiLogOpen;renderAIRequestState();});
$('ai-stop-button').addEventListener('click',async()=>{const activity=currentAIActivity(),room=currentRoom;if(!activity||!room)return;const q=activity.value;try{if(activity.kind==='agent'){if(!['queued','planning','running'].includes(q.status))return;trackAgentJob(await api('/agent/jobs/'+encodeURIComponent(q.id)+'/cancel','POST',{}));}else{if(!['queued','running'].includes(q.status))return;trackAIRequest(await api(`/rooms/${room.id}/ai/requests/${q.id}/cancel`,'POST',{}));}await refreshRooms();}catch(e){toast(e.message);}});
$('ai-retry-button').addEventListener('click',async()=>{const activity=currentAIActivity(),room=currentRoom;if(!activity||!room)return;const q=activity.value;try{if(activity.kind==='agent')trackAgentJob(await api('/agent/jobs/'+encodeURIComponent(q.id)+'/retry','POST',{client_id:crypto.randomUUID()}));else trackAIRequest(await api(`/rooms/${room.id}/ai/requests/${q.id}/retry`,'POST',{client_id:crypto.randomUUID()}));}catch(e){toast(e.message);}});

function trackAgentJob(q){
 if(currentRoom?.kind!=='ai'||(q&&q.room_id!==currentRoom.id))return;activeAgentJob=q||null;clearTimeout(agentPollTimer);agentPollTimer=null;renderAIRequestState();
 if(q&&['queued','planning','running'].includes(q.status)){const roomID=currentRoom.id,jobID=q.id,epoch=messengerEpoch;agentPollTimer=setTimeout(()=>pollAgentJob(roomID,jobID,epoch),900);}
}
async function pollAgentJob(roomID,jobID,epoch){
 if(epoch!==messengerEpoch||currentRoom?.id!==roomID||currentRoom.kind!=='ai')return;
 try{const q=await api('/agent/jobs/'+encodeURIComponent(jobID));if(epoch!==messengerEpoch||currentRoom?.id!==roomID||activeAgentJob?.id!==jobID)return;trackAgentJob(q);if(!['queued','planning','running'].includes(q.status)){await Promise.all([refreshAIFriends(),reloadMessages(true),refreshRooms()]);}}
 catch(e){if(activeAgentJob?.id!==jobID)return;if(e.status===404){trackAgentJob(null);await refreshRooms();return;}if(currentRoom?.id===roomID){$('ai-request-status').textContent='상태 확인 재시도 중 · '+e.message;agentPollTimer=setTimeout(()=>pollAgentJob(roomID,jobID,epoch),1600);}}
}

$('message-text').addEventListener('input',sizeComposer);
$('list-search').addEventListener('input',()=>currentTab==='friends'?renderFriends():currentTab==='ai'?renderAITab():renderRooms());$('search-clear').addEventListener('click',()=>{$('list-search').value='';$('list-search').dispatchEvent(new Event('input'));$('list-search').focus();});
for(const b of document.querySelectorAll('.tab-button'))b.addEventListener('click',()=>switchTab(b.dataset.tab));
$('chat-back').addEventListener('click',()=>{const wasAI=currentRoom?.kind==='ai';closeConversation();switchTab(wasAI&&isAIEnabled()?'ai':'chats',false);});$('welcome-friends').addEventListener('click',()=>{switchTab('friends');$('list-search').focus();});$('edit-profile-button').addEventListener('click',()=>editProfile().catch(e=>toast(e.message)));$('auth-open-button').addEventListener('click',()=>{const r=roomList.find(r=>r.kind==='auth');if(r)selectRoom(r).catch(e=>toast(e.message));});$('chat-peer').addEventListener('click',()=>{if(currentRoom?.kind==='direct'&&currentRoom.peer)showProfile(currentRoom.peer);else if(currentRoom?.kind==='ai')showAIProfile();});$('pin-room').addEventListener('click',async()=>{if(!currentRoom)return;try{await api(`/rooms/${currentRoom.id}/preference`,'PATCH',{pinned:!currentRoom.pinned});await refreshRooms();}catch(e){toast(e.message);}});
// Replace only this UI button's legacy handler; all server settings helpers stay unchanged.
const oldNew=$('new-room-button'),newNew=oldNew.cloneNode(true);oldNew.replaceWith(newNew);newNew.addEventListener('click',showNewGroup);
$('messages').addEventListener('scroll',()=>{if($('messages').scrollHeight-$('messages').scrollTop-$('messages').clientHeight<100){$('new-message-jump').hidden=true;markVisibleRead();}},{passive:true});$('new-message-jump').addEventListener('click',()=>{$('messages').scrollTop=$('messages').scrollHeight;markVisibleRead();});
window.addEventListener('popstate',()=>{if(!currentUser)return;const id=new URLSearchParams(location.search).get('room'),r=roomList.find(v=>v.id===id);if(r)selectRoom(r,false).catch(e=>toast(e.message));else{closeConversation(false);switchTab('chats',false);}});

let sessionReconnectSerial=0,sessionReconnectTimer=null;
function cancelSessionReconnect(){
 sessionReconnectSerial++;clearTimeout(sessionReconnectTimer);sessionReconnectTimer=null;
 document.getElementById('session-reconnect')?.remove();
}
async function restoreWebSession(){
 const serial=++sessionReconnectSerial;
 clearTimeout(sessionReconnectTimer);$('login-screen').hidden=true;
 try {
  const user=await api('/me');if(serial!==sessionReconnectSerial)return;
  document.getElementById('session-reconnect')?.remove();await enter(user);
 } catch(error) {
  if(serial!==sessionReconnectSerial)return;
  if(error.status===401&&error.code==='SESSION_INVALID'){resetSession();return;}
  setConnection('로그인 유지 · 연결 복구 중',false);
  if(!currentUser){
   let panel=document.getElementById('session-reconnect');
   if(!panel){panel=el('section','login-screen');panel.id='session-reconnect';
    panel.append(el('p','','서버 연결을 기다리고 있습니다. 저장된 로그인은 유지됩니다.'),
     action('지금 다시 연결',restoreWebSession,'primary'));document.body.append(panel);}
  }
  sessionReconnectTimer=setTimeout(restoreWebSession,5000);
 }
}
restoreWebSession();

// Native actions require a direct click. The app independently checks the current origin, session and recipient.
function nativeFeature(path){
 const app=navigator.userAgent.match(/OnTechChatAndroid\/(\d+)\.(\d+)\.(\d+)/);
 if(!app||+app[1]<1||(+app[1]===1&&+app[2]<(path.startsWith('answer-location')?3:2))){toast('이 기능은 Android 온테크 채팅 1.3.0 이상에서 사용할 수 있습니다. 먼저 새 APK를 설치하세요.');return;}
 location.href='ontechchat://'+path;
}
function locationCard(m){
 const box=el('div','bubble location-card');box.dataset.locationExpires=String(m.expires_at||0);
 let p;try{p=JSON.parse(m.text);}catch{return el('div','bubble deleted','위치 정보를 읽지 못했습니다.');}
 if(!Number.isFinite(p.latitude)||!Number.isFinite(p.longitude)||Math.abs(p.latitude)>90||Math.abs(p.longitude)>180)return el('div','bubble deleted','위치 형식 오류');
 const expired=()=>m.expires_at<=Date.now()/1000;
 if(expired())return el('div','bubble deleted','공유 위치의 보관 기간이 끝났습니다.');
 box.append(el('strong','','조회한 위치'),el('p','location-caption','위치 확인 요청에 응답한 시점의 위치입니다. 실시간 추적이 아닙니다.'),
 el('div','',p.latitude.toFixed(5)+', '+p.longitude.toFixed(5)),el('small','',new Date(p.captured_at*1000).toLocaleString('ko-KR')+' · '+(p.approximate?'대략적 위치 · ':'')+'정확도 약 '+Math.ceil(p.accuracy_m)+'m'));
 box.append(action('지도에서 보기',()=>{if(expired()){box.replaceChildren(el('span','','공유 위치가 만료되었습니다.'));return;}
 if(confirm('선택한 좌표가 외부 지도 서비스로 전달됩니다. 지도를 열까요?'))location.href='https://www.google.com/maps/search/?api=1&query='+encodeURIComponent(p.latitude+','+p.longitude);
 },'secondary'),el('small','location-expiry','서버 24시간 보관 · 보낸 사람이 삭제 가능'));
 return box;
}
setInterval(()=>{for(const box of document.querySelectorAll('[data-location-expires]'))if(+box.dataset.locationExpires<=Date.now()/1000)box.replaceChildren(el('span','','공유 위치의 보관 기간이 끝났습니다.'));},1000);

$('app-update-button').addEventListener('click',()=>{if(/OnTechChatAndroid\//.test(navigator.userAgent))nativeFeature('app-update');else window.open('https://play.google.com/store/apps/details?id=com.ontechdev.chat','_blank','noopener,noreferrer');});

// 조회 상태와 좌표는 채팅 메시지 대신 독립 팝업에서만 표시합니다.
async function askFriendLocation(user){
 if(!currentUser||user.id===currentUser.id||user.disabled)return;
 const viewer=currentUser.id,body=dialog(shownName(user)+' · 현재 위치');
 const status=el('p','request-status','위치 확인 요청 중…'),result=el('div','location-lookup-result');
 body.append(action('시간대별 이동 경로',()=>openLocationHistory(user),'secondary'));
 status.setAttribute('role','status');body.append(status,result);
 let q=null,timer=null,finished=false,created=Date.now(),deadline=created+120000;
 const active=()=>$('dialog').open&&status.isConnected&&currentUser?.id===viewer;
 const stop=()=>{finished=true;clearTimeout(timer);clearInterval(clock);$('dialog').removeEventListener('close',closed);};
 const cancel=()=>{if(q?.status==='pending')api('/location-requests/'+q.id+'/decision','POST',{decision:'cancel'}).catch(()=>{});};
 const closed=()=>{cancel();stop();};
 $('dialog').addEventListener('close',closed);
 const failures={permission:'상대 휴대전화의 위치 권한이 필요합니다.',location_off:'상대 휴대전화의 위치 기능이 꺼져 있습니다.',timeout:'상대 휴대전화에서 새 위치를 얻지 못했습니다. 위치 설정을 켜고 다시 확인해 주세요.',background_restricted:'상대 휴대전화의 백그라운드 실행이 제한되었습니다. 상대가 앱을 열면 다시 조회할 수 있습니다.',unavailable:'상대 휴대전화에서 위치 요청을 처리하지 못했습니다.'};
 const clock=setInterval(()=>{
  if(!active()){cancel();stop();return;}
  if(Date.now()>=deadline){status.textContent='응답 시간이 초과되었습니다. 상대 휴대전화의 인터넷·위치 권한을 확인하고 다시 조회하세요.';cancel();stop();}
 },1000);
 function render(){
  if(!active()||finished)return;
  if(q.status==='pending'){status.textContent=q.auto_response?'상대 휴대전화에서 현재 위치를 확인하고 있습니다…':'상대의 위치 공유가 꺼져 있어 승인을 기다립니다. 상대 앱에서 요청을 확인해 주세요.';return;}
  stop();
  if(q.status==='responded'){
   const p=q.location;
   if(!p||!Number.isFinite(p.latitude)||!Number.isFinite(p.longitude)||Math.abs(p.latitude)>90||Math.abs(p.longitude)>180){status.textContent='위치 결과가 없거나 만료되었습니다. 다시 조회해 주세요.';return;}
   status.textContent='현재 위치 확인 완료';
   result.append(el('strong','',shownName(user)),el('p','',p.latitude.toFixed(5)+', '+p.longitude.toFixed(5)),
    el('p','',new Date(p.captured_at*1000).toLocaleString('ko-KR')+' · '+(p.approximate?'대략적 위치 · ':'')+'정확도 약 '+Math.ceil(p.accuracy_m)+'m'));
   result.append(nativeAction('지도 앱으로 열기',()=>{
    if(Date.now()/1000>=q.expires_at){toast('위치 조회가 만료되었습니다. 다시 확인해 주세요.');return;}
    if(/OnTechChatAndroid\//.test(navigator.userAgent))nativeFeature('open-location?request='+q.id);
    else window.open('https://www.google.com/maps/search/?api=1&query='+encodeURIComponent(p.latitude+','+p.longitude),'_blank','noopener,noreferrer');
   },'primary wide'));
  }else status.textContent=q.status==='failed'?(failures[q.failure]||failures.unavailable):({declined:'상대가 위치 조회를 거절했습니다.',cancelled:'위치 조회가 취소되었거나 공유가 중지되었습니다.',expired:'위치 요청이 만료되었습니다.',unavailable:'현재 위치를 조회할 수 없는 계정입니다.'}[q.status]||'위치 상태를 확인하지 못했습니다.');
 }
 async function poll(){
  if(!active()||finished){stop();return;}
  try{q=await api('/location-requests/'+q.id);if(!active()||finished)return;render();}
  catch(e){if(active()&&!finished)status.textContent='연결 재시도 중 · '+e.message;}
  if(active()&&!finished)timer=setTimeout(poll,1500);
 }
 try{
  q=await api('/location-requests','POST',{user_id:user.id,confirmed:true,client_id:crypto.randomUUID()});
  if(!active()||finished){cancel();stop();return;}
  deadline=q.expires_at*1000;render();if(!finished)timer=setTimeout(poll,800);
 }catch(e){if(active())status.textContent=e.message;stop();}
}
function locationRequestCard(m){
 let q;try{q=JSON.parse(m.text);}catch{return el('div','bubble deleted','위치 요청을 읽지 못했습니다.');}
 if(!q||!/^[a-zA-Z0-9_-]{8,100}$/.test(q.id||'')||typeof q.expires_at!=='number')return el('div','bubble deleted','위치 요청 정보 없음');
 const box=el('div','bubble location-request-card'),heading=el('strong','','현재 위치 확인 요청'),label=el('p','request-status',''),actions=el('div','request-actions');
 const target=q.target_id===currentUser?.id,requester=q.requester_id===currentUser?.id;
 const state=()=>q.status==='pending'&&q.expires_at<=Date.now()/1000?'expired':q.status;
 const automatic=!!q.auto_response;
 const labels={pending:automatic?'자동 응답 처리 중 · 내 위치 공유 설정에 따라 새 위치를 측정합니다.':'승인 대기 · 상대 위치는 아직 수집하지 않았습니다.',responded:'응답 완료 · 별도의 위치 카드에서 측정 시각·정확도를 확인하세요.',declined:'거절됨 · 위치를 수집하지 않았습니다.',cancelled:'요청 취소됨',expired:'5분이 지나 만료됐습니다. 새 요청이 필요합니다.',unavailable:'요청을 처리할 수 없는 계정 또는 대화입니다.'};
 box.append(heading,el('p','',target?(q.requester_name||'친구')+'님이 내 현재 위치를 요청했습니다.':(q.target_name||'친구')+'님의 현재 위치를 요청했습니다.'),label,actions,
 el('small','location-expiry','상대 동의 후 1회 측정 · 자동 추적 없음 · 응답 좌표 최대 24시간 보관'));
 const decision=async kind=>{if(state()!=='pending'){toast('이미 처리됐거나 만료된 요청입니다.');return;}
 if(!confirm(kind==='decline'?'이 요청을 거절할까요? 위치는 전송하지 않습니다.':'위치 확인 요청을 취소할까요?'))return;
 for(const b of actions.querySelectorAll('button'))b.disabled=true;
 try{q=await api('/location-requests/'+q.id+'/decision','POST',{decision:kind});await reloadMessages();}catch(e){toast(e.message);}finally{update();}};
 function update(){const st=state();label.textContent=labels[st]||'알 수 없는 요청 상태';actions.replaceChildren();
 if(st==='pending'&&target&&!automatic){actions.append(nativeAction('동의하고 내 위치 측정',()=>{if(state()!=='pending'){update();return;}nativeFeature('answer-location?request='+q.id);},'primary'),action('거절',()=>decision('decline'),'text-button'));
 }else if(st==='pending'&&requester)actions.append(action('요청 취소',()=>decision('cancel'),'text-button'));
 }
 update();box.dataset.requestExpires=String(q.expires_at);box.dataset.requestPending=String(q.status==='pending');return box;
}
setInterval(()=>{for(const card of document.querySelectorAll('[data-request-expires][data-request-pending="true"]'))if(+card.dataset.requestExpires<=Date.now()/1000){card.dataset.requestPending='false';card.querySelector('.request-status').textContent='요청이 만료되었습니다. 새 요청이 필요합니다.';card.querySelector('.request-actions').replaceChildren();}},1000);

$('location-preferences-button').addEventListener('click',()=>{
 openHistorySettings();
});

function nativeAction(label,handler,cls='secondary'){const b=el('button',cls,label);b.type='button';b.addEventListener('click',handler);return b;}

$('clear-ai-chat').addEventListener('click',async()=>{
 const room=currentRoom;if(!room||!['ai','direct','chat','auth'].includes(room.kind))return;const ai=room.kind==='ai',auth=room.kind==='auth';
 const question=ai?'이 AI 대화의 질문과 답변을 모두 삭제할까요? 진행 중인 응답과 작업은 중지합니다. 작업공간 파일은 유지되며 대화는 복구할 수 없습니다.':auth?'개인 수신함의 현재 메일 내용을 모두 삭제할까요? 삭제한 과거 메일은 수동 재검사에서도 다시 표시되지 않으며 이후 새 메일은 계속 받을 수 있습니다.':'이전 대화를 내 계정에서 모두 삭제할까요? 내 모든 기기에 적용되며 되돌릴 수 없습니다. 상대방의 대화와 첨부파일은 유지됩니다. 이후 새 메시지는 계속 받을 수 있습니다.';
 if(!confirm(question))return;
 const button=$('clear-ai-chat');button.disabled=true;
 try{
  await api('/rooms/'+encodeURIComponent(room.id)+(ai?'/ai/messages':'/messages'),'DELETE');
  if(currentRoom?.id===room.id){loadingSerial++;displayedMessages=[];pageHasMore=false;if(typeof clearComposerRoom==='function')clearComposerRoom(room.id);if(ai){trackAIRequest(null);trackAgentJob(null);}renderTimeline();}
  await refreshRooms();if(currentRoom?.id===room.id)await reloadMessages(true);toast(ai?'AI 대화 내용을 삭제했습니다.':auth?'개인 수신함 내용을 삭제했습니다.':'내 계정에서 대화 내용을 삭제했습니다.');
 }catch(e){toast(e.message);}finally{button.disabled=false;}
});
