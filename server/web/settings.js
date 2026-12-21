'use strict';
// 설정은 현재 관리자 세션으로 저장합니다. 관리자 비밀번호를 재입력하거나 저장하지 않습니다.
// 메일 비밀번호/서비스 계정 키는 새로 입력할 때만 보내고, 조회 응답에는 다시 포함하지 않습니다.
function canOpenWindowsFirewallFromBrowser(hostname, windowsHelper) {
 return !!windowsHelper && ['localhost','127.0.0.1','[::1]','::1'].includes(hostname);
}
let settingsModal = null;
function closeSettings() {
 if (settingsModal) { settingsModal.close(); settingsModal.remove(); settingsModal = null; }
}
async function showSettings(initialTab = 'general') {
 if (currentUser?.role !== 'superadmin') return;
 const [snapshot, users] = await Promise.all([api('/settings'), api('/users')]);
 const s = snapshot.settings;
 closeSettings();
 const modal = el('dialog', 'settings-dialog'); modal.id = 'settings-dialog'; settingsModal = modal;
 const header = el('header', 'settings-head'), heading = el('div');
 heading.append(el('p', 'eyebrow', 'SERVER SETTINGS · v'+snapshot.version), el('h2', '', '서버 설정'));
 header.append(heading, action('닫기', closeSettings, 'secondary'));
 const banner = el('div', 'settings-banner', snapshot.pending_apply ? '저장된 변경사항이 있습니다. 「저장 후 적용」으로 서버에 반영하세요.' : '관리자 로그인 확인됨 · 비밀번호 재입력 없이 저장합니다.');
 const notice = el('p', 'settings-notice', snapshot.migration_notice || '메일 비밀번호는 최초 등록·변경 때만 입력합니다. 빈칸으로 저장하면 기존 값이 유지됩니다.');
 const tabs = el('nav', 'settings-tabs'); tabs.setAttribute('aria-label', '설정 범주');
 const panels = el('div', 'settings-panels'), refs = {}, sections = {};
 let activeTab = initialTab, serviceAccountJSON = '', keyReading = false;
 function section(id, name, sub) {
  const p = el('section', 'settings-panel'); p.id = 'settings-panel-' + id; p.hidden = true;
  p.append(el('h3', '', name), el('p', 'subtle', sub)); sections[id] = p; panels.append(p);
  const b = action(name, () => activate(id), 'settings-tab'); b.dataset.tab = id; b.setAttribute('aria-controls', p.id); tabs.append(b); return p;
 }
 function activate(id) {
  activeTab = id in sections ? id : 'general';
  for (const [k, p] of Object.entries(sections)) p.hidden = k !== activeTab;
  for (const b of tabs.children) { b.classList.toggle('active', b.dataset.tab === activeTab); b.setAttribute('aria-pressed', String(b.dataset.tab === activeTab)); }
  panels.scrollTop = 0;
 }
 function field(parent, key, label, tag = 'input', hint = '') {
  const l = el('label', 'settings-field', label), n = el(tag); n.id = 'setting-' + key; l.append(n);
  if (hint) l.append(el('small', '', hint)); parent.append(l); refs[key] = n; return n;
 }
 function input(parent, key, label, type, value, hint) {
  const n = field(parent, key, label, 'input', hint); n.type = type; n.value = value ?? ''; n.autocomplete = type === 'password' ? 'new-password' : 'off'; return n;
 }
 function area(parent, key, label, value, hint) { const n = field(parent, key, label, 'textarea', hint); n.value = value ?? ''; n.rows = 3; return n; }
 function check(parent, key, label, value, hint) {
  const l = el('label', 'settings-check'), n = el('input'); n.type = 'checkbox'; n.id = 'setting-' + key; n.checked = !!value;
  l.append(n, el('span', '', label)); if (hint) l.append(el('small', '', hint)); parent.append(l); refs[key] = n; return n;
 }
 function details(parent, title) { const d = el('details', 'settings-details'); d.append(el('summary', '', title)); parent.append(d); return d; }
 function option(select, value, label) { const o = el('option', '', label); o.value = value; select.append(o); }
 const splitValues = text => text.split(/[\n,]/).map(v => v.trim()).filter(Boolean);
 const general = section('general', '일반', '대화·파일·사용자 정보는 유지됩니다. 관리자 권한은 로그인 세션으로 확인합니다.');
 const overview = el('div', 'settings-overview'); overview.append(el('span', '', '설정 파일'), el('code', '', snapshot.config_path), el('span', '', '서버 수신 주소'), el('code', '', snapshot.listen)); general.append(overview);
 const commonGrid = el('div', 'settings-grid'); general.append(commonGrid);
 let n = input(commonGrid, 'max-file', '첨부파일 1개 제한 (MiB)', 'number', s.max_file_bytes / 1048576); n.min = '0.001'; n.max = '100'; n.step = '0.001';
 n = input(commonGrid, 'quota', '전체 첨부 저장량 (GiB)', 'number', s.storage_quota_bytes / 1073741824); n.min = '0.01'; n.step = '0.01';
 n = input(commonGrid, 'session', '로그인 유지', 'number', s.session_hours); n.hidden = true; n.closest('label').hidden = true;
  commonGrid.append(el('p', 'settings-session-note', '직접 로그아웃하기 전까지 로그인을 유지합니다. 비밀번호 변경·계정 사용 중지 시 로그인 권한이 해제됩니다.'));
 n = input(commonGrid, 'retention', '수신 메일 보관 (분)', 'number', s.auth_retention_minutes, '새로 전달한 인증 메일의 서버 보관 시간입니다. (기본 180분 = 3시간)'); n.min = '1'; n.max = '1440';
 n = input(commonGrid, 'messages', '최대 메시지 수', 'number', s.max_messages); n.min = '100'; n.max = '100000';
 const auState = s.auto_update || { enabled: true, check_interval_minutes: 30 };
 check(general, 'auto-update-enabled', 'PC 서버 GitHub 자동 업데이트', auState.enabled !== false, 'GitHub 정식 릴리스에 새 서버 버전이 있으면 SHA-256 검증 후 자동으로 다운로드·업데이트합니다. (30분 주기)');
 const auStatusEl = el('p', 'settings-session-note', (snapshot.auto_update_status && snapshot.auto_update_status.message) || '');
 const auActions = el('div', 'row');
 auActions.append(action('서버 업데이트 지금 확인', async () => {
  auStatusEl.textContent = 'GitHub 최신 서버 버전을 확인하는 중…';
  const r = await api('/api/settings/server-update/check', { method: 'POST', body: '{}' });
  auStatusEl.textContent = r.message || ('현재 v' + (r.current_version || snapshot.version));
  toast(r.update_available ? ('새 서버 버전 v' + r.latest_version + ' 확인됨') : '현재 최신 서버 버전입니다.');
 }, 'secondary'));
 general.append(auActions, auStatusEl);
 general.append(action('사용자 관리 · 추가', async () => { closeSettings(); await showAdminV113(); }, 'secondary'));
 general.append(el('p', 'settings-session-note', '로그인 비밀번호 자체 변경은 「계정」 메뉴에서 합니다. 설정 저장에는 비밀번호를 다시 묻지 않습니다.'));

 const aiState=s.ai||{}, aiPanel=section('ai','AI 대화','사용할 AI를 켜고 기본 모델만 고르면 됩니다.');
 const aiTop=el('div','settings-ai-top');aiPanel.append(aiTop);
 check(aiTop,'ai-enabled','AI 대화 사용',aiState.enabled);
 const defaultModel=field(aiTop,'ai-default-model','기본 모델','select');
 const aiProvidersBox=el('div','settings-ai-list');aiPanel.append(aiProvidersBox);
 let aiProviderRows=[],aiModelRows=[],aiTestLocal,aiTestLive;
 const unique=v=>[...new Set((v||[]).filter(Boolean))];
 const rowInput=(parent,label,type,value)=>{const l=el('label','settings-field',label),x=el('input');x.type=type;x.value=value??'';l.append(x);parent.append(l);return x;};
 const providerMeta={
  antigravity_cli:{id:'antigravity-cli',title:'Antigravity',hint:'트레이 로컬 AI CLI 연결',exe:'agy',defaultModel:'default',defaultName:'Antigravity',defaultEffort:'provider_default',efforts:['low','medium','high','xhigh','max']},
  codex_cli:{id:'codex-cli',title:'Codex',hint:'서버 Codex 로그인',exe:'codex',defaultModel:'gpt-6-astra',defaultName:'Codex',defaultEffort:'medium',efforts:['low','medium','high','xhigh','max','ultra']},
  claude_cli:{id:'claude-cli',title:'Claude Code',hint:'트레이 로컬 AI CLI 연결',exe:'claude',defaultModel:'sonnet',defaultName:'Claude Code',defaultEffort:'high',efforts:['low','medium','high','xhigh','max']},
  openai_compatible:{id:'openai',title:'OpenAI API',hint:'API 키 연결',exe:'',base:'https://api.openai.com/v1',defaultModel:'gpt-4.1',defaultName:'OpenAI API',defaultEffort:'provider_default',efforts:['low','medium','high']}
 };
 const providerTitle=t=>providerMeta[t]?.title||t;
 const defaultCLIExecutable=t=>providerMeta[t]?.exe||'';
 const antigravityModels=['default','gemini-4-neon-high','gemini-4-neon-medium','gemini-4-neon-low','gemini-4-carbon-medium','gemini-4-hydrogen-high','gemini-4-hydrogen-medium','gemini-4-hydrogen-low','claude-opus-5-5-high','claude-sonnet-5-5-high'];
 const agyModelList=el('datalist');agyModelList.id='agy-model-presets';for(const m of antigravityModels)option(agyModelList,m,m==='default'?'default (agy 기본 모델)':m);aiPanel.append(agyModelList);
 const openAIModels=['gpt-4.1','gpt-4.1-mini','gpt-5','gpt-5-mini','o4-mini'];
 const openAIModelList=el('datalist');openAIModelList.id='openai-model-presets';for(const m of openAIModels)option(openAIModelList,m,m);aiPanel.append(openAIModelList);
 const codexModelEfforts={
  'gpt-6-astra':['low','medium','high','xhigh','max','ultra'],
  'gpt-6-sol':['low','medium','high','xhigh','max','ultra'],
  'gpt-6-luna':['low','medium','high','xhigh','max'],
  'gpt-5.6-sol':['low','medium','high','xhigh','max','ultra'],
  'gpt-5.6-terra':['low','medium','high','xhigh','max','ultra'],
  'gpt-5.6-luna':['low','medium','high','xhigh','max'],
  'gpt-5.5':['low','medium','high','xhigh']
 };
 const codexDefaultEffort={'gpt-6-astra':'medium','gpt-6-sol':'medium','gpt-6-luna':'medium','gpt-5.6-sol':'low','gpt-5.6-terra':'medium','gpt-5.6-luna':'medium','gpt-5.5':'medium'};
 function refreshDefaultModels(){
  const current=defaultModel.value||aiState.default_model_id||'';defaultModel.replaceChildren();
  for(const row of aiModelRows.filter(x=>x.enabled.checked&&x.providerRow?.enabled.checked&&x.model.value.trim()))option(defaultModel,row.id,providerTitle(row.providerRow.type)+' · '+row.model.value.trim());
  if(!defaultModel.options.length)option(defaultModel,'','먼저 아래에서 AI 연결을 켜세요');
  else if([...defaultModel.options].some(o=>o.value===current))defaultModel.value=current;
  else defaultModel.value=defaultModel.options[0].value;
 }
 function syncRemoveButtons(providerRow){
  const list=aiModelRows.filter(x=>x.providerID===providerRow.id);
  for(const r of list){if(r.remove)r.remove.hidden=list.length<=1;}
 }
 function modelField(parent,providerRow,value){
  if(providerRow.type==='antigravity_cli'){
   const x=rowInput(parent,'모델','text',value||'default');x.placeholder='default (agy 기본 모델)';x.setAttribute('list',agyModelList.id);return x;
  }
  const presets=providerRow.type==='claude_cli'?['sonnet','opus','fable']:providerRow.type==='codex_cli'?Object.keys(codexModelEfforts):[];
  if(!presets.length){
   const x=rowInput(parent,'모델','text',value||'');x.placeholder='gpt-4.1';x.setAttribute('list',openAIModelList.id);return x;
  }
  const l=el('label','settings-field','모델'),x=el('select');for(const name of unique([value,...presets]))if(name)option(x,name,name);x.value=value||presets[0];l.append(x);parent.append(l);return x;
 }
 function addSimpleModel(providerRow,v={}){
  const card=el('div','settings-ai-model-row'),enabled=el('input');enabled.type='checkbox';enabled.checked=v.enabled!==false;enabled.hidden=true;
  const grid=el('div','settings-ai-model-grid');card.append(enabled,grid);
  const model=modelField(grid,providerRow,v.model||'');
  const effortLabel=el('label','settings-field','추론 강도'),effort=el('select');effortLabel.append(effort);grid.append(effortLabel);
  let supported=[],allowed=[],row=null;
  const syncEfforts=()=>{
   const presets=providerRow.type==='codex_cli'?(codexModelEfforts[model.value]||providerMeta.codex_cli.efforts):(providerMeta[providerRow.type]?.efforts||[]);
   supported=unique([...(v.supported_efforts||[]),...presets]);allowed=unique([...(v.allowed_efforts||[]),...supported]);
   const efforts=unique(['provider_default',...allowed]),previous=effort.value||v.default_effort||'',providerDefault=providerRow.type==='codex_cli'?(codexDefaultEffort[model.value]||'medium'):(providerMeta[providerRow.type]?.defaultEffort||'provider_default');
   effort.replaceChildren();for(const e of efforts)option(effort,e,e==='provider_default'?'기본':e);
   effort.value=efforts.includes(previous)?previous:(efforts.includes(providerDefault)?providerDefault:'provider_default');
   if(row){row.allowed=allowed;row.supported=supported;}
  };
  const remove=action('삭제',()=>{aiModelRows=aiModelRows.filter(x=>x.card!==card);card.remove();syncRemoveButtons(providerRow);refreshDefaultModels();},'text-button danger settings-ai-del');
  grid.append(remove);
  const id=v.id||providerRow.id+'-'+Date.now().toString(36)+'-'+Math.random().toString(36).slice(2,6);
  row={card,id,providerID:providerRow.id,providerRow,model,enabled,effort,remove,name:v.name||'',allowed,supported,source:v.capability_source||'provider',checked:v.capability_checked_at||Math.floor(Date.now()/1000)};
  const modelChanged=()=>{syncEfforts();refreshDefaultModels();};syncEfforts();aiModelRows.push(row);model.addEventListener('input',modelChanged);model.addEventListener('change',modelChanged);providerRow.models.append(card);syncRemoveButtons(providerRow);refreshDefaultModels();
 }
 const builtInOrder=['antigravity_cli','codex_cli','claude_cli','openai_compatible'];
 const savedProviders=Array.isArray(aiState.providers)?aiState.providers:[];
 const usedProviderIDs=new Set(),orderedProviders=[];
 for(const type of builtInOrder){
  const meta=providerMeta[type];
  const existing=savedProviders.find(x=>x.type===type)||savedProviders.find(x=>x.id===meta.id);
  if(existing){orderedProviders.push(existing);usedProviderIDs.add(existing.id);}
  else orderedProviders.push({id:meta.id,name:meta.title,type,enabled:false,timeout_seconds:type==='openai_compatible'?120:180,concurrency:type==='openai_compatible'?2:1,base_url:meta.base||'',executable:meta.exe||'',has_api_key:false});
 }
 for(const extra of savedProviders)if(!usedProviderIDs.has(extra.id))orderedProviders.push(extra);
 for(const p of orderedProviders){
  const meta=providerMeta[p.type]||{title:p.name||p.type,hint:'',exe:''};
  const card=el('section','settings-ai-card'+(p.enabled?' is-enabled':''));
  const head=el('label','settings-ai-card-head'),enabled=el('input');enabled.type='checkbox';enabled.checked=!!p.enabled;
  const titleWrap=el('div','settings-ai-card-title');titleWrap.append(el('strong','',providerTitle(p.type)),el('span','subtle',meta.hint));
  const pill=el('span','settings-ai-pill',p.enabled?'사용 중':'꺼짐');
  head.append(enabled,titleWrap,pill);card.append(head);
  const body=el('div','settings-ai-card-body');card.append(body);
  const providerRow={id:p.id,type:p.type,source:p,enabled,card,models:el('div','settings-ai-model-list'),key:null,clear:null,base:null,executable:null};
  if(p.type==='openai_compatible'){
   providerRow.key=rowInput(body,p.has_api_key?'API 키 (저장됨 · 바꿀 때만 입력)':'API 키','password','');
   providerRow.key.placeholder=p.has_api_key?'저장된 키 유지':'sk-...';providerRow.key.autocomplete='new-password';
  }
  body.append(providerRow.models);
  const foot=el('div','settings-ai-card-foot');
  const add=action('+ 모델 추가',()=>addSimpleModel(providerRow,{enabled:true,model:meta.defaultModel||'',default_effort:meta.defaultEffort||'provider_default'}),'text-button');
  foot.append(add);body.append(foot);
  const adv=el('details','settings-ai-adv');adv.append(el('summary','','고급 설정'));
  if(p.type==='openai_compatible'){
   providerRow.base=rowInput(adv,'API 주소','text',p.base_url||'https://api.openai.com/v1');
   providerRow.clear=el('input');providerRow.clear.type='checkbox';const clearLabel=el('label','settings-check');clearLabel.append(providerRow.clear,el('span','',p.has_api_key?'저장된 API 키 삭제':'저장된 API 키 삭제 (현재 키 없음)'));adv.append(clearLabel);
  }else{
   providerRow.executable=rowInput(adv,'CLI 실행 경로 (비우면 자동 탐색)','text',p.executable||'');providerRow.executable.placeholder=defaultCLIExecutable(p.type);
   if(p.type==='antigravity_cli'||p.type==='claude_cli')adv.append(el('p','subtle','Windows 비밀번호 없이 사용하려면 서버 PC 트레이 우클릭 → 「로컬 AI CLI 연결 (Antigravity·Claude)」을 한 번 켜 주세요.'));
  }
  body.append(adv);
  aiProvidersBox.append(card);aiProviderRows.push(providerRow);
  enabled.addEventListener('change',()=>{card.classList.toggle('is-enabled',enabled.checked);pill.textContent=enabled.checked?'사용 중':'꺼짐';refreshDefaultModels();});
  const savedModels=(aiState.models||[]).filter(x=>x.provider_id===p.id);
  if(savedModels.length){for(const m of savedModels)addSimpleModel(providerRow,m);}
  else if(meta.defaultModel){addSimpleModel(providerRow,{id:p.id+'-'+meta.defaultModel.replace(/[^A-Za-z0-9._-]/g,'-'),name:meta.defaultName+' '+meta.defaultModel,model:meta.defaultModel,enabled:true,default_effort:meta.defaultEffort||'provider_default',allowed_efforts:meta.efforts||[],supported_efforts:meta.efforts||[],capability_source:'provider'});}
 }
 refreshDefaultModels();if(aiState.default_model_id&&[...defaultModel.options].some(o=>o.value===aiState.default_model_id))defaultModel.value=aiState.default_model_id;
 const aiTestStatus=el('p','settings-session-note','연결 확인 전'),aiTestControls=el('div','settings-controls');aiTestLocal=action('설정 확인',()=>performAITest(false),'secondary');aiTestLive=action('실제 모델 테스트',()=>performAITest(true),'secondary');aiTestControls.append(aiTestLocal,aiTestLive);aiPanel.append(aiTestStatus,aiTestControls);

 const mcpPanel = section('mcp', '커넥터 · MCP', 'GitHub·Notion·웹검색 등 외부 서비스 커넥터와 MCP 서버를 설치·연동하면 온테크 AI가 대화 중 즉시 도구로 사용할 수 있습니다. (서버 재시작 불필요)');
 const mcpRuntimeBar = el('div', 'mcp-runtime-bar', '런타임 확인 중…');
 const mcpStatusMsg = el('p', 'settings-session-note', '커넥터를 연결하면 즉시 저장·적용됩니다. AI 채팅창에서 자연어로 요청하면 온테크 AI가 연결된 커넥터 도구를 자동 실행합니다.');
 const mcpPresetBox = el('div', 'mcp-preset-grid');
 const mcpListBox = el('div', 'mcp-server-list');
 const mcpFormWrap = details(mcpPanel, '+ 직접 커넥터 · MCP 추가 (npm 패키지 · 로컬 stdio · 원격 HTTP)');
 const mcpForm = el('div', 'mcp-custom-form');
 mcpFormWrap.append(mcpForm);

 const mcpInput = (parent, label, type, value, placeholder = '') => {
  const l = el('label', '', label), i = el('input');
  i.type = type; i.value = value ?? ''; i.placeholder = placeholder;
  l.append(i); parent.append(l); return i;
 };
 const mcpArea = (parent, label, placeholder = '') => {
  const l = el('label', '', label), t = el('textarea');
  t.rows = 2; t.placeholder = placeholder;
  l.append(t); parent.append(l); return t;
 };
 const parseKVLines = (text, sep = '=') => {
  const out = {};
  for (const raw of (text || '').split(/\r?\n/)) {
   const line = raw.trim();
   if (!line) continue;
   const idx = line.indexOf(sep);
   if (idx <= 0) continue;
   const k = line.slice(0, idx).trim(), v = line.slice(idx + 1).trim();
   if (k) out[k] = v;
  }
  return out;
 };

 const mcpNameIn = mcpInput(mcpForm, 'MCP 이름', 'text', '', '예: 지식 메모리 MCP, 사내 API MCP');
 const mcpIdIn = mcpInput(mcpForm, '고유 ID (비우면 자동 생성)', 'text', '', '예: memory, github-mcp');
 const mcpDescIn = mcpInput(mcpForm, '설명 (선택)', 'text', '', 'AI가 이 MCP를 언제 쓰면 좋은지 한 줄 설명');
 const mcpRowSel = el('div', 'settings-grid');
 const mcpTrLabel = el('label', '', '연결 방식'), mcpTrSel = el('select');
 option(mcpTrSel, 'stdio', 'stdio (npm 패키지 설치 · 로컬 실행)');
 option(mcpTrSel, 'http', 'http (Streamable HTTP JSON-RPC URL)');
 mcpTrLabel.append(mcpTrSel);
 const mcpScopeLabel = el('label', '', '사용 권한'), mcpScopeSel = el('select');
 option(mcpScopeSel, 'admin_only', '관리자 전용 (권장)');
 option(mcpScopeSel, 'all_users', '전체 사용자 허용');
 mcpScopeLabel.append(mcpScopeSel);
 mcpRowSel.append(mcpTrLabel, mcpScopeLabel);
 mcpForm.append(mcpRowSel);

 const mcpStdioFields = el('div', 'mcp-transport-group');
 const mcpPkgIn = mcpInput(mcpStdioFields, 'npm 패키지 자동 설치 (선택 · 입력 시 node로 자동 설정)', 'text', '', '예: @modelcontextprotocol/server-memory');
 const mcpCmdIn = mcpInput(mcpStdioFields, '직접 실행 명령 (npm 미사용 시)', 'text', '', '예: node, python, uvx 또는 절대 경로');
 const mcpArgsIn = mcpArea(mcpStdioFields, '실행 인자 (줄바꿈으로 구분)', '예: D:\\SharedDocs');
 const mcpEnvIn = mcpArea(mcpStdioFields, '일반 환경변수 (KEY=VALUE, 줄바꿈 구분)', 'NODE_ENV=production');
 const mcpSecEnvIn = mcpArea(mcpStdioFields, '비밀 환경변수 (KEY=VALUE · 암호화 저장, API 토큰 등)', 'GITHUB_PERSONAL_ACCESS_TOKEN=ghp_...');
 mcpForm.append(mcpStdioFields);

 const mcpHttpFields = el('div', 'mcp-transport-group');
 const mcpUrlIn = mcpInput(mcpHttpFields, 'HTTP MCP 엔드포인트 URL', 'url', '', 'https://example.com/mcp 또는 http://127.0.0.1:8080/mcp');
 const mcpHdrIn = mcpArea(mcpHttpFields, '일반 HTTP 헤더 (Name: value, 줄바꿈 구분)', 'X-Client: OnTechChat');
 const mcpSecHdrIn = mcpArea(mcpHttpFields, '비밀 HTTP 헤더 (Name: value · 암호화 저장)', 'Authorization: Bearer ...');
 mcpForm.append(mcpHttpFields);

 const mcpTimeoutIn = mcpInput(mcpForm, '호출 타임아웃 (초 · 5~300)', 'number', '45', '45');
 const syncMCPTransport = () => {
  const isHTTP = mcpTrSel.value === 'http';
  mcpStdioFields.hidden = isHTTP;
  mcpHttpFields.hidden = !isHTTP;
 };
 mcpTrSel.addEventListener('change', syncMCPTransport);
 syncMCPTransport();

 const setMCPStatus = (text, isErr = false) => {
  mcpStatusMsg.textContent = text;
  mcpStatusMsg.classList.toggle('error', isErr);
 };

 let mcpOAuthWatchTimer = null;
 let mcpOAuthVisHandler = null;
 const stopMCPOAuthWatch = () => {
  clearInterval(mcpOAuthWatchTimer);
  mcpOAuthWatchTimer = null;
  if (mcpOAuthVisHandler) {
   document.removeEventListener('visibilitychange', mcpOAuthVisHandler);
   mcpOAuthVisHandler = null;
  }
 };
 const launchMCPOAuth = async (srv, hostCard = null) => {
  const isNativeApp = /OnTechChatAndroid\//.test(navigator.userAgent);
  setMCPStatus(`「${srv.name}」 OAuth 인증 정보를 준비하고 있습니다…`);
  let body = {};
  const tryStart = async () => api('/mcp/servers/' + encodeURIComponent(srv.id) + '/oauth/start', 'POST', body);
  let res;
  try {
   res = await tryStart();
  } catch (e) {
   if ((e.message || '').includes('Client ID')) {
    const cid = prompt(`「${srv.name}」 OAuth Client ID를 입력하세요:`);
    if (!cid || !cid.trim()) { setMCPStatus('OAuth 연결을 취소했습니다.'); return; }
    const csec = prompt(`「${srv.name}」 OAuth Client Secret (없으면 비워두고 확인):`) || '';
    body = { client_id: cid.trim(), client_secret: csec.trim() };
    res = await tryStart();
   } else {
    toast(e.message || 'OAuth 로그인 준비에 실패했습니다.');
    throw e;
   }
  }

  let popup = null;
  if (!isNativeApp) {
   popup = window.open(res.authorize_url, 'ontech-mcp-oauth', 'width=640,height=780,noopener=no');
  }

  // Always show an inline real <a href> button (required on Android WebView where window.open is disabled,
  // and as a popup-blocker fallback on desktop browsers).
  document.querySelectorAll('.mcp-oauth-banner').forEach(n => n.remove());
  const banner = el('div', 'mcp-oauth-banner');
  const isLoopback = !!res.loopback_fallback;
  banner.append(
   el('strong', '', `🔐 「${srv.name}」 OAuth 로그인 준비 완료`),
   el('p', '', isLoopback
    ? '이 MCP 서비스는 로컬(localhost) 콜백만 허용합니다. 서버 PC 브라우저에서는 로그인 직후 자동 완료되며, 휴대폰·다른 PC 브라우저에서 로그인 후 「연결할 수 없음」 화면이 뜨면 브라우저 주소창의 전체 URL(code=… 포함)을 복사해 아래에 붙여넣고 「연결 완료」를 누르세요.'
    : (isNativeApp
      ? '아래 「브라우저에서 OAuth 로그인 열기」를 눌러 휴대폰 브라우저에서 로그인을 완료한 뒤 앱으로 돌아오면 자동으로 연결됩니다.'
      : (popup ? '새 창에서 OAuth 로그인을 완료하면 자동으로 연동됩니다. 창이 보이지 않으면 아래 버튼을 눌러 주세요.' : '팝업이 차단되었습니다. 아래 버튼을 눌러 OAuth 로그인을 진행하세요.')))
  );
  const linkRow = el('div', 'mcp-oauth-banner-actions');
  const openLink = el('a', 'primary mcp-oauth-link', isNativeApp ? '🌐 브라우저에서 OAuth 로그인 열기' : '🌐 OAuth 로그인 창 열기');
  openLink.href = res.authorize_url;
  if (!isNativeApp) {
   openLink.target = '_blank';
   openLink.rel = 'noopener noreferrer';
  }
  const copyBtn = action('링크 복사', async () => {
   await navigator.clipboard.writeText(res.authorize_url);
   toast('OAuth 로그인 링크를 복사했습니다.');
  }, 'secondary');
  const checkNowBtn = action('연결 상태 확인', async () => {
   await refreshMCPPanel();
   toast('커넥터 상태를 새로고침했습니다.');
  }, 'secondary');
  linkRow.append(openLink, copyBtn, checkNowBtn);
  banner.append(linkRow);
  if (isLoopback) {
   const manualRow = el('div', 'mcp-oauth-manual-row');
   const cbInput = el('input');
   cbInput.type = 'url';
   cbInput.placeholder = '리다이렉트된 주소 붙여넣기 (http://127.0.0.1:.../callback?code=...&state=...)';
   const completeBtn = action('연결 완료', async () => {
    const val = (cbInput.value || '').trim();
    if (!val) { toast('리다이렉트된 콜백 URL을 붙여넣어 주세요.'); cbInput.focus(); return; }
    completeBtn.disabled = true;
    try {
     const doneRes = await api('/mcp/servers/' + encodeURIComponent(srv.id) + '/oauth/complete', 'POST', { callback_url: val });
     stopMCPOAuthWatch();
     banner.remove();
     const msg = `「${srv.name}」 OAuth 연결 완료 · ${doneRes.message || ''}`;
     setMCPStatus(msg, !doneRes.test_ok);
     toast(msg);
     await refreshMCPPanel();
    } catch (e) {
     setMCPStatus(e.message, true);
     toast(e.message);
    } finally {
     completeBtn.disabled = false;
    }
   }, 'primary');
   manualRow.append(cbInput, completeBtn);
   banner.append(manualRow);
  }
  if (hostCard && hostCard.isConnected) {
   hostCard.append(banner);
  } else {
   mcpStatusMsg.after(banner);
  }
  banner.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  setMCPStatus(isLoopback
   ? `「${srv.name}」 로컬 콜백 방식으로 OAuth 로그인을 준비했습니다. 로그인 완료 후 자동 연동되거나 콜백 URL을 붙여넣어 완료하세요.`
   : (isNativeApp
     ? `「${srv.name}」 아래 「브라우저에서 OAuth 로그인 열기」 버튼을 눌러 로그인하세요.`
     : `「${srv.name}」 OAuth 로그인 창을 열었습니다. 로그인을 완료하면 자동으로 연동됩니다…`));

  stopMCPOAuthWatch();
  const startedAt = Date.now(), prevTested = srv.last_tested_at || 0;
  const checkProgress = async () => {
   if (Date.now() - startedAt > 300000 || !$('settings-dialog')?.open) {
    stopMCPOAuthWatch(); return;
   }
   try {
    const listRes = await api('/mcp/servers');
    const cur = (listRes.servers || []).find(x => x.id === srv.id);
    if (cur && ((cur.oauth_connected && cur.last_tested_at > prevTested) || (popup && popup.closed))) {
     stopMCPOAuthWatch();
     await refreshMCPPanel();
     if (cur.oauth_connected) {
      const msg = `「${cur.name}」 OAuth 연결 완료 · ${cur.last_test_message || ''}`;
      setMCPStatus(msg);
      toast(msg);
     }
    }
   } catch {}
  };
  mcpOAuthVisHandler = () => { if (!document.hidden) checkProgress(); };
  document.addEventListener('visibilitychange', mcpOAuthVisHandler);
  mcpOAuthWatchTimer = setInterval(checkProgress, 2000);
 };

 const mcpAddBtn = action('MCP 설치 · 연동 추가', async () => {
  const transport = mcpTrSel.value;
  const name = mcpNameIn.value.trim() || mcpPkgIn.value.trim();
  if (!name) { setMCPStatus('MCP 이름을 입력하세요.', true); return; }
  const payload = {
   id: mcpIdIn.value.trim(),
   name,
   description: mcpDescIn.value.trim(),
   enabled: true,
   transport,
   access_scope: mcpScopeSel.value,
   timeout_seconds: Number(mcpTimeoutIn.value) || 45,
   test_now: true
  };
  if (transport === 'stdio') {
   payload.package_name = mcpPkgIn.value.trim();
   payload.command = mcpCmdIn.value.trim();
   payload.args = (mcpArgsIn.value || '').split(/\r?\n/).map(v => v.trim()).filter(Boolean);
   payload.env = parseKVLines(mcpEnvIn.value, '=');
   payload.secret_env = parseKVLines(mcpSecEnvIn.value, '=');
   payload.install_now = !!payload.package_name;
  } else {
   payload.url = mcpUrlIn.value.trim();
   payload.headers = parseKVLines(mcpHdrIn.value, ':');
   payload.secret_headers = parseKVLines(mcpSecHdrIn.value, ':');
  }
  mcpAddBtn.disabled = true;
  setMCPStatus(payload.install_now ? 'npm 패키지를 설치하고 MCP 연결을 테스트하고 있습니다 (최대 1~2분 소요)…' : 'MCP 서버를 등록하고 연결을 테스트하고 있습니다…');
  try {
   const res = await api('/mcp/servers', 'POST', payload);
   mcpNameIn.value = ''; mcpIdIn.value = ''; mcpDescIn.value = ''; mcpPkgIn.value = ''; mcpCmdIn.value = '';
   mcpArgsIn.value = ''; mcpEnvIn.value = ''; mcpSecEnvIn.value = ''; mcpUrlIn.value = ''; mcpHdrIn.value = ''; mcpSecHdrIn.value = '';
   mcpFormWrap.open = false;
   setMCPStatus('MCP 추가 완료: ' + res.server.name + (res.server.last_test_message ? ' · ' + res.server.last_test_message : ''));
   await refreshMCPPanel();
   if (res.server?.transport === 'http' && res.server?.oauth_required && confirm(`「${res.server.name}」 커넥터는 OAuth 로그인이 필요합니다.\n지금 브라우저에서 OAuth 로그인 창을 열까요?`)) {
    await launchMCPOAuth(res.server);
   }
  } catch (e) {
   setMCPStatus(e.message, true);
  } finally {
   mcpAddBtn.disabled = false;
  }
 }, 'primary');
 mcpForm.append(mcpAddBtn);

 function renderMCPRuntimes(rt) {
  mcpRuntimeBar.replaceChildren();
  for (const [key, label] of [['node', 'Node.js'], ['npm', 'npm'], ['python', 'Python'], ['uvx', 'uvx']]) {
   const info = rt?.[key];
   const chip = el('span', 'mcp-runtime-chip ' + (info?.available ? 'ok' : 'missing'), (info?.available ? '✓ ' : '✕ ') + label);
   if (info?.path) chip.title = info.path;
   mcpRuntimeBar.append(chip);
  }
 }

 async function refreshMCPPanel() {
  try {
   const [presetsRes, listRes] = await Promise.all([api('/mcp/presets'), api('/mcp/servers')]);
   renderMCPRuntimes(listRes.runtimes || presetsRes.runtimes);
   const existingIDs = new Set((listRes.servers || []).map(x => x.id));

   mcpPresetBox.replaceChildren();
   for (const preset of presetsRes.presets || []) {
    const card = el('div', 'mcp-preset-card');
    const titleLine = (preset.icon ? preset.icon + ' ' : '') + preset.name;
    card.append(el('strong', '', titleLine), el('small', '', preset.description));
    const meta = el('div', 'mcp-preset-meta', preset.package_name || preset.url || preset.transport.toUpperCase());
    const installed = preset.transport !== 'http' && existingIDs.has(preset.id);
    const btnLabel = preset.transport === 'http' ? 'URL 직접 연결' : (installed ? '연결됨' : (preset.needs_secret_key ? '토큰 입력 후 연결' : '원클릭 설치 · 연결'));
    const btn = action(btnLabel, async () => {
     if (preset.transport === 'http') {
      mcpFormWrap.open = true;
      mcpNameIn.value = preset.name;
      mcpIdIn.value = '';
      mcpDescIn.value = preset.description;
      mcpTrSel.value = 'http';
      mcpScopeSel.value = preset.access_scope || 'admin_only';
      mcpUrlIn.value = preset.url || '';
      syncMCPTransport();
      mcpUrlIn.focus();
      return;
     }
     let extraArgs = [];
     let secretEnv = {};
     if (preset.needs_arg) {
      const ans = prompt(preset.name + '\n\n' + preset.needs_arg + '을(를) 입력하세요:');
      if (!ans || !ans.trim()) return;
      extraArgs = [ans.trim()];
     }
     if (preset.needs_secret_key) {
      const token = prompt(preset.name + '\n\n암호화 저장할 ' + (preset.needs_secret_label || preset.needs_secret_key) + '을(를) 입력하세요:');
      if (!token || !token.trim()) return;
      secretEnv[preset.needs_secret_key] = token.trim();
     }
     btn.disabled = true;
     setMCPStatus(`「${preset.name}」 커넥터를 설치하고 도구를 확인하고 있습니다…`);
     try {
      const res = await api('/mcp/servers', 'POST', {
       id: preset.id,
       name: preset.name,
       description: preset.description,
       enabled: true,
       transport: preset.transport,
       package_name: preset.package_name,
       args: extraArgs,
       secret_env: secretEnv,
       access_scope: preset.access_scope || 'admin_only',
       timeout_seconds: 45,
       install_now: true,
       test_now: true
      });
      setMCPStatus('커넥터 연결 완료: ' + res.server.name + (res.server.last_test_message ? ' · ' + res.server.last_test_message : ''));
      await refreshMCPPanel();
     } catch (e) {
      setMCPStatus(e.message, true);
     } finally {
      btn.disabled = false;
     }
    }, preset.transport === 'http' || installed ? 'secondary' : 'primary');
    if (installed) btn.disabled = true;
    card.append(meta, btn);
    mcpPresetBox.append(card);
   }

   mcpListBox.replaceChildren();
   const servers = listRes.servers || [];
   if (!servers.length) {
    mcpListBox.append(el('p', 'subtle', '아직 연동된 MCP 서버가 없습니다. 위 추천 프리셋을 원클릭 설치하거나 직접 추가해 보세요.'));
    return;
   }
   for (const srv of servers) {
    const card = el('section', 'settings-ai-card mcp-server-card' + (srv.enabled ? ' is-enabled' : ''));
    const head = el('div', 'mcp-card-head');
    const toggleWrap = el('label', 'mcp-card-toggle');
    const chk = el('input'); chk.type = 'checkbox'; chk.checked = !!srv.enabled;
    chk.addEventListener('change', async () => {
     chk.disabled = true;
     try {
      await api('/mcp/servers/' + encodeURIComponent(srv.id), 'PATCH', { enabled: chk.checked, description: srv.description });
      await refreshMCPPanel();
     } catch (e) { setMCPStatus(e.message, true); chk.checked = !chk.checked; }
     finally { chk.disabled = false; }
    });
    const titleBox = el('div', 'settings-ai-card-title');
    titleBox.append(el('strong', '', srv.name + ' (' + srv.id + ')'));
    if (srv.description) titleBox.append(el('span', 'subtle', srv.description));
    toggleWrap.append(chk, titleBox);

    const badges = el('div', 'mcp-badges');
    badges.append(
     el('span', 'settings-ai-pill', (srv.transport || 'stdio').toUpperCase()),
     el('span', 'settings-ai-pill', srv.access_scope === 'all_users' ? '전체 사용자' : '관리자 전용'),
     el('span', 'settings-ai-pill', '도구 ' + (srv.tool_count || 0) + '개')
    );
    if (srv.transport === 'http') {
     if (srv.oauth_connected) badges.append(el('span', 'settings-ai-pill', '🔑 OAuth 연결됨'));
     else if (srv.oauth_required) badges.append(el('span', 'settings-ai-pill', '🔐 OAuth 필요'));
    }
    head.append(toggleWrap, badges);
    card.append(head);

    const detailLine = srv.transport === 'http'
     ? 'URL: ' + (srv.url || '')
     : (srv.package_name ? '패키지: ' + srv.package_name + (srv.installed ? ' (설치됨)' : ' (미설치)') : '명령: ' + srv.command + (srv.args?.length ? ' ' + srv.args.join(' ') : ''));
    const secretInfo = [...(srv.secret_env_keys || []), ...(srv.secret_header_keys || [])];
    const metaText = detailLine + (secretInfo.length ? ' · 암호화 비밀: ' + secretInfo.join(', ') : '');
    card.append(el('p', 'mcp-meta-line', metaText));
    if (srv.last_test_message) {
     card.append(el('p', 'mcp-test-line ' + (srv.last_test_ok ? 'ok' : 'fail'), (srv.last_test_ok ? '✓ ' : '⚠ ') + srv.last_test_message));
    }
    if (Array.isArray(srv.tools) && srv.tools.length) {
     const td = el('details', 'mcp-tools-details');
     td.append(el('summary', '', `사용 가능한 MCP 도구 (${srv.tools.length}개)`));
     const ul = el('ul', 'mcp-tools-ul');
     for (const t of srv.tools) {
      const li = el('li');
      li.append(el('code', '', t.name));
      if (t.description) li.append(document.createTextNode(' — ' + t.description));
      ul.append(li);
     }
     td.append(ul);
     card.append(td);
    }

    const actions = el('div', 'mcp-card-actions');
    if (srv.transport === 'http') {
     const oauthBtn = action(srv.oauth_connected ? 'OAuth 재연결' : 'OAuth 로그인 연결', async () => {
      oauthBtn.disabled = true;
      try { await launchMCPOAuth(srv, card); } catch (e) { setMCPStatus(e.message, true); toast(e.message); }
      finally { oauthBtn.disabled = false; }
     }, srv.oauth_required && !srv.oauth_connected ? 'primary' : 'secondary');
     actions.append(oauthBtn);
     if (srv.oauth_connected) {
      actions.append(action('OAuth 해제', async () => {
       if (!confirm(`「${srv.name}」 저장된 OAuth 토큰을 삭제할까요?`)) return;
       await api('/mcp/servers/' + encodeURIComponent(srv.id) + '/oauth/disconnect', 'POST', {});
       setMCPStatus(`${srv.name} OAuth 연결을 해제했습니다.`);
       await refreshMCPPanel();
      }, 'secondary'));
     }
    }
    const testBtn = action('연결 테스트', async () => {
     testBtn.disabled = true;
     setMCPStatus(`「${srv.name}」 MCP 연결 및 도구 목록을 확인하는 중…`);
     try {
      const res = await api('/mcp/servers/' + encodeURIComponent(srv.id) + '/test', 'POST', {});
      setMCPStatus(`${srv.name}: ${res.message}`, !res.ok);
      await refreshMCPPanel();
     } catch (e) { setMCPStatus(e.message, true); }
     finally { testBtn.disabled = false; }
    }, 'secondary');
    actions.append(testBtn);
    if (srv.transport === 'stdio' && srv.package_name) {
     const instBtn = action(srv.installed ? '패키지 업데이트' : '패키지 설치', async () => {
      instBtn.disabled = true;
      setMCPStatus(`「${srv.name}」 npm 패키지를 설치/업데이트하는 중…`);
      try {
       const res = await api('/mcp/servers/' + encodeURIComponent(srv.id) + '/install', 'POST', {});
       setMCPStatus(`${srv.name}: ${res.server?.last_test_message || '설치 완료'}`);
       await refreshMCPPanel();
      } catch (e) { setMCPStatus(e.message, true); }
      finally { instBtn.disabled = false; }
     }, 'secondary');
     actions.append(instBtn);
    }
    const scopeBtn = action(srv.access_scope === 'all_users' ? '관리자 전용으로 전환' : '전체 사용자 허용', async () => {
     const nextScope = srv.access_scope === 'all_users' ? 'admin_only' : 'all_users';
     await api('/mcp/servers/' + encodeURIComponent(srv.id), 'PATCH', { access_scope: nextScope, description: srv.description });
     setMCPStatus(`${srv.name} 권한을 ${nextScope === 'all_users' ? '전체 사용자 허용' : '관리자 전용'}으로 변경했습니다.`);
     await refreshMCPPanel();
    }, 'secondary');
    const secretBtn = action('비밀 키 설정', async () => {
     const isHTTP = srv.transport === 'http';
     const sample = isHTTP ? 'Authorization: Bearer ...' : 'API_TOKEN=값';
     const raw = prompt(`「${srv.name}」 암호화 비밀 ${isHTTP ? 'HTTP 헤더' : '환경변수'} 설정\n형식: ${sample}`);
     if (!raw || !raw.trim()) return;
     const sep = isHTTP ? ':' : '=';
     const parsed = parseKVLines(raw, sep);
     if (!Object.keys(parsed).length) { setMCPStatus(`올바른 형식(${sample})으로 입력하세요.`, true); return; }
     const patch = { description: srv.description };
     if (isHTTP) patch.secret_headers = parsed;
     else patch.secret_env = parsed;
     await api('/mcp/servers/' + encodeURIComponent(srv.id), 'PATCH', patch);
     setMCPStatus(`${srv.name} 비밀 키를 암호화 저장했습니다. 「연결 테스트」로 확인하세요.`);
     await refreshMCPPanel();
    }, 'secondary');
    const delBtn = action('삭제', async () => {
     if (!confirm(`「${srv.name}」 커넥터 연동과 설치된 패키지를 삭제할까요?`)) return;
     await api('/mcp/servers/' + encodeURIComponent(srv.id), 'DELETE');
     setMCPStatus(`「${srv.name}」 커넥터를 삭제했습니다.`);
     await refreshMCPPanel();
    }, 'text-button danger');
    actions.append(secretBtn, scopeBtn, delBtn);
    card.append(actions);
    mcpListBox.append(card);
   }
  } catch (e) {
   setMCPStatus('MCP 목록을 불러오지 못했습니다: ' + e.message, true);
  }
 }

 mcpPanel.append(
  mcpRuntimeBar,
  mcpStatusMsg,
  el('p', 'selection-note', '추천 커넥터 · MCP 원클릭 설치'),
  mcpPresetBox,
  mcpFormWrap,
  el('p', 'selection-note', '연결된 커넥터 · MCP 목록'),
  mcpListBox
 );
 refreshMCPPanel();

 const mail = section('mail', '네이버 메일', '제목 필터 → 수신 사용자 선택 → 저장 후 적용 → 메일 수집 테스트');
 check(mail, 'mail-enabled', '조건 일치 메일 자동 전달 켜기', s.mail.enabled, '체크 후 저장 후 적용해야 백그라운드 수집이 시작됩니다.');
 const mailGrid=el('div','settings-grid');mail.append(mailGrid);
 input(mailGrid,'mail-user','네이버 메일 ID','text',s.mail.username);
 input(mailGrid,'mail-password','앱 비밀번호 · 새 값만 입력','password','',snapshot.has_mail_password?'저장되어 있음 · 비우면 기존 비밀번호 유지':'네이버 앱 비밀번호를 입력하세요.').maxLength=1024;
 const folderInput=input(mailGrid,'mail-folder','메일 폴더','text',s.mail.folder||'INBOX');
 const folderList=el('datalist');folderList.id='mail-folder-list';folderInput.setAttribute('list',folderList.id);mail.append(folderList);
 const subjectFilters=area(mailGrid,'mail-subject-filter','제목에 포함할 문구 · 한 줄에 하나',s.mail.subject_filter??((s.mail.rules||[])[0]?.code_pattern||''),'최대 20개, 각 200자. 제목에 하나라도 포함되면 전달하며 여러 조건이 맞아도 한 번만 전달합니다. 빈 줄은 무시하며 영어 대소문자·연속 공백은 구분하지 않습니다. 쉼표는 문구의 일부입니다.');
 subjectFilters.rows=4;subjectFilters.maxLength=8020;subjectFilters.placeholder='로그인 코드\n이메일 인증';
 const recipientDetails=details(mail,'여러 사용자에게 같은 메일 전달');recipientDetails.open=true;
 recipientDetails.append(el('p','subtle','선택한 사용자 각각의 개인 수신함으로 제목과 본문을 전달합니다.'));
 const enabledUsers=users.filter(u=>!u.disabled),selectedNames=s.mail.recipient_usernames??[s.mail.owner_username];
 const recipientsBox=el('div','settings-recipient-list');recipientDetails.append(recipientsBox);const recipientChecks=[];
 for(const u of enabledUsers){const c=check(recipientsBox,'recipient-'+u.id,u.username,selectedNames.includes(u.username));recipientChecks.push({name:u.username,node:c});}
 if(!enabledUsers.length)recipientsBox.append(el('p','settings-warning','수신할 사용자를 서버 관리에서 먼저 추가하세요.'));
 const mailTiming=details(mail,'확인 간격·수동 검사 범위'),mailTimingGrid=el('div','settings-grid');mailTiming.append(mailTimingGrid);
 let mailNum=input(mailTimingGrid,'mail-poll','자동 확인 간격 (초)','number',s.mail.poll_seconds||15);mailNum.min='5';mailNum.max='3600';
 mailNum=input(mailTimingGrid,'mail-age','수동 검사: 최근 몇 분','number',s.mail.max_age_minutes||180,'최근 50개 후보 중 이 범위에 해당하는 메일을 다시 확인합니다.');mailNum.min='1';mailNum.max='1440';
 const mailLive=el('p','settings-session-note');mailLive.id='mail-live-status';mail.append(mailLive);
 function renderMailStatus(status){mailLive.textContent='실행 서버 '+snapshot.version+' · 자동 전달 '+(status?.enabled?'켜짐':'꺼짐')+' · '+(status?.checked_at?new Date(status.checked_at*1000).toLocaleTimeString()+' / '+status.state:'아직 수집 실행 기록 없음')+(snapshot.pending_apply?' · 저장한 설정이 아직 적용되지 않았습니다.':'');}
 renderMailStatus(snapshot.mail_status);
 const discoveryStatus=el('pre','mail-diagnostics');discoveryStatus.id='mail-discovery-status';discoveryStatus.setAttribute('role','status');discoveryStatus.textContent='메일 수집 테스트를 누르면 설치된 서버 PC에서 로그인 → 메일 조회 → 제목 비교 → 본문 처리 → 실제 메시지 생성을 확인합니다.';
 const discoverFolders=action('메일 수집 테스트',performMailCollection,'primary');discoverFolders.id='mail-collect-test';
 const discoverRules=action('연결·폴더만 확인',performDiscovery,'secondary');discoverRules.id='mail-discover-folders';
 const mailActions=el('div','settings-inline-actions');mailActions.append(discoverFolders,discoverRules);mail.append(mailActions,discoveryStatus);
 mail.append(action('진단 결과 복사',async()=>{await navigator.clipboard.writeText(discoveryStatus.textContent);toast('진단 결과를 복사했습니다.');},'secondary'));
 mail.append(el('p','subtle','수집 테스트는 화면의 메일 설정으로 1회 실행하며 설정을 저장하지 않습니다. 이미 전달한 메일은 중복 생성하지 않습니다. 연결·폴더 확인만으로는 메시지가 전달되지 않습니다.'));
 const mailStatusTimer=setInterval(async()=>{if(!modal.isConnected)return;try{const state=await api('/settings');if(modal.isConnected){snapshot.pending_apply=state.pending_apply;renderMailStatus(state.mail_status);}}catch{}},10000);

 const network = section('network', '외부 접속', '여러 사용자가 LTE·5G에서 접속할 공통 HTTPS 주소를 지정합니다. 사용자마다 별도 계정으로 로그인합니다.');

 const automatic = details(network, '도메인 HTTPS 자동 설정'); automatic.open = true;
 const ac = snapshot.auto_https || {};
 input(automatic,'https-domain','도메인','text',ac.domain||'','예: chat.ontechdev.com · https://와 포트 없이 입력').placeholder='chat.ontechdev.com';
 input(automatic,'https-email','인증서 연락 이메일 (선택)','email',ac.email||'');
 check(automatic,'https-terms',"Let's Encrypt 약관에 동의하고 이 도메인의 인증서 자동 발급·갱신을 신청합니다.",!!ac.accept_terms);
 const terms=el('a','','인증서 이용 약관');terms.href='https://letsencrypt.org/repository/';terms.target='_blank';terms.rel='noopener noreferrer';automatic.append(terms);
 automatic.append(el('p','subtle','Cloudflare A 레코드는 서버 공인 IP, 프록시는 DNS 전용으로 설정하세요. 인증서 발급과 접속에는 외부 TCP 443 → 이 서버 TCP 443 연결이 필요합니다.'));
 const httpsStatus=el('p','settings-session-note');httpsStatus.style.whiteSpace='pre-line';automatic.append(httpsStatus);
 let httpsCurrent=snapshot.https_status||{};
 function renderHTTPS(v){httpsCurrent=v;httpsStatus.textContent=(v.url?v.url+'\n':'')+(v.message||'설정 전')+(v.not_after?'\n인증서 만료: '+new Date(v.not_after).toLocaleString():'');}
 renderHTTPS(httpsCurrent);
 async function configureHTTPS(enabled){
  busy(true);httpsApply.disabled=true;httpsOff.disabled=true;setError('');
  try{
   if(enabled&&!refs['https-terms'].checked)throw new Error('인증서 이용 약관에 동의해 주세요.');
   if(!confirm(enabled?'도메인 HTTPS 설정만 저장하고 적용합니다. 기존 IP 접속은 유지됩니다. 다른 미저장 입력은 반영되지 않습니다. 진행할까요?':'도메인 자동 HTTPS 수신을 중지할까요? 기존 IP 접속과 저장된 인증서는 유지됩니다.'))return;
   const result=await api('/settings/https','POST',{revision:snapshot.revision,enabled,domain:refs['https-domain'].value.trim().toLowerCase(),email:refs['https-email'].value.trim(),accept_terms:refs['https-terms'].checked});
   banner.textContent='HTTPS 설정 적용 중…';await waitForSettingsApply(result.revision);await showSettings('network');
  }catch(e){setError(e.message);}finally{busy(false);httpsApply.disabled=false;httpsOff.disabled=false;}
 }
 const httpsApply=action('자동 HTTPS 설정·적용',()=>configureHTTPS(true),'primary');
 const httpsOff=action('자동 HTTPS 중지',()=>configureHTTPS(false),'secondary');httpsOff.hidden=!ac.enabled;
 const httpsCheck=action('인증서 다시 확인',async()=>{httpsCheck.disabled=true;try{renderHTTPS(await api('/settings/https/check','POST',{}));}catch(e){setError(e.message);}finally{httpsCheck.disabled=false;}},'secondary');
 httpsCheck.disabled=!httpsCurrent.enabled;
 const httpsFirewall=action('서버 Windows 방화벽에 443 허용',()=>{location.href='ontechchat-admin://https-firewall';},'secondary');
 httpsFirewall.disabled=!ac.enabled||!canOpenWindowsFirewallFromBrowser(location.hostname,snapshot.network?.windows_firewall_ui);
 const httpsUse=action('도메인 접속 주소 복사',async()=>{try{if(httpsCurrent.state!=='certificate_ready')throw new Error('먼저 인증서 확인을 완료하세요.');if(navigator.clipboard?.writeText)await navigator.clipboard.writeText(httpsCurrent.url);else{const t=document.createElement('textarea');t.value=httpsCurrent.url;modal.append(t);t.select();const ok=document.execCommand('copy');t.remove();if(!ok)throw new Error('표시된 도메인 주소를 직접 복사하세요.');}toast('도메인 주소를 복사했습니다.');}catch(e){setError(e.message);}},'secondary');
 automatic.append(httpsApply,httpsFirewall,httpsCheck,httpsUse,httpsOff);
 automatic.append(el('p','subtle','방화벽 버튼은 서버 PC의 트레이 → 서버 설정에서 사용할 수 있습니다. Windows 관리자 승인 후 443만 추가합니다. 공유기 포트 전달은 공유기에서 설정해야 합니다. 인증서 확인 후 휴대전화 LTE·5G로 도메인을 열어 보세요.'));
 const httpsTimer=setInterval(async()=>{if(!modal.open||!httpsCurrent.enabled)return;try{renderHTTPS(await api('/settings/https'));}catch{}},5000);
 modal.addEventListener('close',()=>clearInterval(httpsTimer),{once:true});
 input(network, 'public-url', '사용자에게 공유할 HTTPS 주소', 'url', s.public_url, '예: https://chat.example.com 또는 인증서가 준비된 https://공인IP:포트').placeholder = 'https://chat.example.com';
 const addressStatus = el('p', 'settings-network-status', s.public_url ? '주소가 저장되어 있습니다. 실제 LTE·5G 접속을 확인했다는 뜻은 아닙니다.' : '외부 주소 미설정 · 현재는 서버 PC에서만 접속합니다.'); network.append(addressStatus);
 const address = el('code', 'settings-share-address', s.public_url || '외부 주소를 입력하고 저장 후 적용하세요.'); network.append(address);
 const copyAddress = action('저장된 접속 주소 복사', async () => { try { if (!s.public_url) throw new Error('먼저 외부 HTTPS 주소를 저장하세요.'); if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(s.public_url); else { const t = document.createElement('textarea'); t.value = s.public_url; modal.append(t); t.select(); const ok = document.execCommand('copy'); t.remove(); if (!ok) throw new Error('표시된 주소를 직접 복사하세요.'); } toast('주소를 복사했습니다.'); } catch (e) { setError(e.message); } }, 'secondary'); network.append(copyAddress);
 network.append(el('p', 'settings-warning', '공유 주소 입력만으로 HTTPS가 생성되지는 않습니다. 위 자동 HTTPS 설정에서 인증서를 준비하세요. 127.0.0.1은 외부 사용자용 주소가 아닙니다. HTTP로 비밀번호나 인증번호를 공개하지 마세요.'));
 const mode = snapshot.network?.mode || 'local';
 const networkGuide = details(network, '기존 HTTPS 프록시를 사용하는 경우');
 networkGuide.append(el('p', 'subtle', '같은 PC의 HTTPS 프록시를 사용할 때는 서버 수신 주소 127.0.0.1:8787을 유지합니다. 프록시는 원래 Host를 전달하고 실시간 메시지 버퍼링을 끕니다.'));
 networkGuide.append(el('p', 'subtle', '공인 IP 직접 접속도 가능하지만 해당 IP에 유효한 인증서와 TLS 수신 설정이 필요합니다. 사설 IP·CGNAT·이중 공유기에서는 단순 포트 포워딩만으로 접속되지 않을 수 있습니다.'));
 networkGuide.append(el('p', 'subtle', '연결 준비 후 휴대전화 Wi-Fi를 끄고 공유 주소로 로그인·채팅·첨부파일을 확인하세요. 관리자 화면은 관리자 계정에만 표시됩니다.'));
 if (snapshot.network?.caddyfile) { networkGuide.append(el('b', '', '저장된 도메인 기준 Caddyfile 예제'), el('pre', '', snapshot.network.caddyfile), el('p', 'subtle', '예제만 제공합니다. Caddy 설치·DNS·공유기 설정은 별도이며 자동 실행하지 않습니다.')); }
 if (mode === 'direct_tls') networkGuide.append(el('p', 'subtle', '현재는 서버의 직접 TLS 설정을 사용합니다. 인증서·수신 주소 파일 설정은 유지합니다.'));
 network.append(el('p', 'settings-session-note', '관리자 계정을 공유하지 마세요. 「서버 관리 → 사용자 추가」 후 일반 채팅방에 초대합니다. 인증번호 수신은 메일 탭에서 별도로 선택합니다.'));


 const firewall = details(network, 'Windows 방화벽 · 수신 포트 진단'); firewall.open = true;
 firewall.id = 'network-firewall-panel';
 const diag = snapshot.active_network?.diagnostic || snapshot.network?.diagnostic;
 if (diag) {
  const facts = el('div', 'settings-overview');
  for (const [title,value] of [['실행 중 수신 주소',diag.listen],['외부 접속 포트',diag.public_port || '미설정'],['직접 TLS 설정',diag.tls_configured ? '경로 설정됨 (인증서 신뢰는 별도 확인)' : '없음'],['수신 범위',diag.loopback ? '서버 PC 내부만' : '외부 인터페이스 포함']]) facts.append(el('span','',title),el('code','',String(value)));
  firewall.append(facts);
  for (const text of diag.warnings || []) firewall.append(el('p','settings-warning',text));
 }
 firewall.append(el('p','subtle','Ping이 성공해도 TCP 포트나 HTTPS가 열렸다는 뜻은 아닙니다. 직접 공인 IP라면 공유기 설정 대신 서버 실제 수신 주소·Windows 방화벽·TLS를 확인합니다.'));
 const canOpenFirewall = canOpenWindowsFirewallFromBrowser(location.hostname, snapshot.network?.windows_firewall_ui);
 const openFirewall = action('Windows 방화벽 설정 열기', () => {
  if (!canOpenFirewall) return;
  if (!confirm('이 브라우저가 실행 중인 서버 PC의 Windows 관리 도구를 엽니다. UAC 승인 후 대상 포트를 확인하세요. 버튼만 눌러서는 방화벽이 변경되지 않습니다.')) return;
  location.href = 'ontechchat-admin://firewall';
 }, 'secondary');
 openFirewall.id='network-firewall-open'; openFirewall.disabled=!canOpenFirewall;
 firewall.append(openFirewall);
 firewall.append(el('p','subtle','서버 PC에서 새 설치본으로 업데이트한 뒤 사용하세요. 「외부 HTTPS 주소 → 저장 후 적용」 후 이 도구를 엽니다. 관리자 비밀번호 재입력은 없지만 Windows 관리자 승인과 단일 포트 허용 확인은 필요합니다.'));
 firewall.append(el('p','subtle','휴대전화·다른 PC에서는 원격 Windows 방화벽을 변경하지 않습니다. 서버 PC의 트레이 우클릭 → 방화벽·포트 설정 또는 시작 메뉴를 이용하세요.'));
 firewall.append(el('p','settings-warning','이 도구는 OnTechChat.Server.exe + 저장된 외부 주소의 TCP 포트 한 개만 허용/제거합니다. UDP·전체 포트·다른 앱·기본 방화벽 정책은 변경하지 않습니다. 별도 Caddy/nginx 프록시에는 그 실행 파일의 규칙이 필요합니다.'));

 const fcm = section('fcm', '푸시 알림', '앱이 닫혀 있을 때의 알림은 FCM을 사용합니다. 각 사용자의 앱 기기 등록은 별도로 필요합니다.');
 check(fcm, 'fcm-enabled', 'FCM 푸시 사용', s.fcm.enabled); input(fcm, 'fcm-project', 'Firebase 프로젝트 ID', 'text', s.fcm.project_id);
 const keyCard = el('div', 'settings-secret-card'), keyStatus = el('b', '', snapshot.has_fcm_key ? '발송 키가 저장되어 있습니다.' : '아직 발송 키가 없습니다.');
 keyCard.append(keyStatus, el('p', 'subtle', '새 키를 선택하지 않으면 저장된 키를 유지합니다. 비밀키 원문은 다시 표시하지 않습니다.'));
 const keyInput = field(keyCard, 'fcm-file', '새 서비스 계정 JSON 선택'); keyInput.type = 'file'; keyInput.accept = '.json,application/json'; fcm.append(keyCard);
 keyInput.addEventListener('change', async () => {
  serviceAccountJSON = ''; const file = keyInput.files[0]; if (!file) return; keyReading = true;
  try { if (file.size > 65536) throw new Error('Firebase 키 파일은 64KiB 이하여야 합니다.'); const text = await file.text(), v = JSON.parse(text); if (v.type !== 'service_account' || !v.client_email || !v.private_key) throw new Error('Firebase 서비스 계정 JSON이 아닙니다.'); serviceAccountJSON = text; keyStatus.textContent = '새 키 선택됨 · 저장 전'; if (!refs['fcm-project'].value && v.project_id) refs['fcm-project'].value = v.project_id; }
  catch (e) { keyInput.value = ''; setError(e.message); } finally { keyReading = false; }
 });
 check(fcm, 'fcm-clear', '저장된 Firebase 발송 키 삭제', false, 'FCM 푸시를 끈 상태에서만 삭제합니다.');
 const footer = el('footer', 'settings-footer'); footer.append(el('p', 'settings-session-note', '관리자 세션 인증 중 · 저장 시 비밀번호 재입력 없음'));
 const error = el('p', 'settings-error'); error.id = 'settings-error'; error.setAttribute('role', 'alert');
 const controls = el('div', 'settings-controls'), reload = action('다시 읽기', async () => { if (confirm('미저장 입력을 버리고 다시 읽을까요?')) await showSettings(activeTab); }, 'secondary');
 const save = action('저장', () => performSave(false), 'secondary'); save.id = 'settings-save';
 const apply = action('저장 후 적용', () => performSave(true), 'primary'); apply.id = 'settings-apply';
 controls.append(reload, save, apply); footer.append(error, controls); modal.append(header, banner, notice, tabs, panels, footer); document.body.append(modal);
 function setError(text) { error.textContent = text; error.classList.remove('success'); }
 function busy(value) { for (const b of [reload, save, apply, discoverFolders, discoverRules, aiTestLocal, aiTestLive]) if(b)b.disabled = value; }
 function collectAI(){
  const providers=aiProviderRows.map(x=>{const p=x.source;return {id:p.id,name:p.name||providerTitle(p.type),type:p.type,enabled:x.enabled.checked,timeout_seconds:p.timeout_seconds||(p.type==='openai_compatible'?120:180),concurrency:p.concurrency||(p.type==='openai_compatible'?2:1),base_url:x.base?(x.base.value.trim()||'https://api.openai.com/v1'):(p.base_url||''),api_key:x.key?x.key.value:'',clear_api_key:x.clear?x.clear.checked:false,has_api_key:!!p.has_api_key,executable:x.executable?(x.executable.value.trim()||defaultCLIExecutable(p.type)):(p.executable||''),work_dir:p.work_dir||''};});
  const models=aiModelRows.filter(x=>x.model.value.trim()).map(x=>({id:x.id,provider_id:x.providerID,name:x.name||x.model.value.trim(),model:x.model.value.trim(),enabled:x.enabled.checked,default_effort:x.effort.value||'provider_default',allowed_efforts:x.allowed,supported_efforts:x.supported,capability_source:x.source,capability_checked_at:x.checked}));
  return {enabled:refs['ai-enabled'].checked,default_model_id:refs['ai-default-model'].value,request_timeout_seconds:aiState.request_timeout_seconds||120,concurrency:aiState.concurrency||2,queue_limit:aiState.queue_limit||16,per_user_per_minute:aiState.per_user_per_minute||12,context_max_bytes:aiState.context_max_bytes||131072,system_prompt:aiState.system_prompt||'',providers,models};
 }
 function payload() {
  if (keyReading) throw new Error('키 파일을 읽는 중입니다. 잠시 후 저장하세요.');
  const recipients = [...new Set(recipientChecks.filter(c => c.node.checked).map(c => c.name))].filter(Boolean);
  const m={enabled:refs['mail-enabled'].checked,username:refs['mail-user'].value,password:refs['mail-password'].value,host:'imap.naver.com:993',folder:refs['mail-folder'].value,account:s.mail.account||'naver-main',recipient_usernames:recipients,subject_filter:refs['mail-subject-filter'].value.trim(),poll_seconds:Number(refs['mail-poll'].value),max_age_minutes:Number(refs['mail-age'].value)};
  return {revision:snapshot.revision, settings:{public_url:refs['public-url'].value, max_file_bytes:Math.round(Number(refs['max-file'].value)*1048576), storage_quota_bytes:Math.round(Number(refs.quota.value)*1073741824), session_hours:Number(refs.session.value), auth_retention_minutes:Number(refs.retention.value), max_messages:Number(refs.messages.value), auto_update:{enabled:refs['auto-update-enabled'].checked, check_interval_minutes:30}, mail:m, fcm:{enabled:refs['fcm-enabled'].checked, project_id:refs['fcm-project'].value, service_account_json:serviceAccountJSON, clear_key:refs['fcm-clear'].checked}, ai:collectAI()}};
 }
 async function performSave(doApply) {
  busy(true); setError('');
  try {
   const request = payload(); request.apply = doApply;
   const result = await api('/settings', 'POST', request); refs['mail-password'].value = ''; serviceAccountJSON = ''; keyInput.value = '';
   if (doApply) { closeSettings(); toast('저장했습니다. 설정을 적용하는 중입니다.'); await waitForSettingsApply(result.revision); if (typeof refreshAICatalog === 'function') await refreshAICatalog().catch(()=>{}); if (typeof refreshAIFriends === 'function') await refreshAIFriends().catch(()=>{}); await showSettings(activeTab); toast('설정을 적용했습니다.'); }
   else { await showSettings(activeTab); toast('JSON에 저장했습니다. 실제 변경은 저장 후 적용을 눌러 반영하세요.'); }
  } catch (e) { setError(e.message); if (!modal.isConnected) toast(e.message); } finally { busy(false); }
 }
 async function performAITest(live) {
  const modelID=refs['ai-default-model'].value.trim();if(!modelID){setError('AI 기본 모델 ID를 먼저 입력하세요.');return;}
  const row=aiModelRows.find(x=>x.id===modelID),effort=row?.effort.value||'provider_default';
  if(live&&!confirm('실제 모델 호출은 계정 한도 또는 API 비용을 사용할 수 있습니다. 한 번 호출할까요?'))return;
  busy(true);setError('');aiTestStatus.textContent=live?'실제 모델 호출 중…':'설정과 실행 환경 확인 중…';
  try{const result=await api('/settings/test-ai','POST',{revision:snapshot.revision,ai:collectAI(),model_id:modelID,effort,live});if(result.ok){const isCLI=!!result.cli_diagnostics,found=result.resolved_executable?(' · CLI='+result.resolved_executable):(isCLI&&result.executable_found===false?' · CLI 경로 자동 발견 안 됨':'');aiTestStatus.textContent=live?('실제 호출 성공 · sent='+((result.sent_effort)||'provider_default')+(result.observed_model?' · model='+result.observed_model:'')):('설정 확인 완료'+found+' · 실제 동작은 모델 테스트로 확인');aiTestStatus.classList.add('success');}else{aiTestStatus.textContent='사용 불가 · '+(result.error||(result.reason==='credential_missing'?'API 키를 입력한 뒤 다시 확인하세요.':result.reason==='executable_missing'?'서버에서 CLI를 찾지 못했습니다. 트레이 우클릭 → 「로컬 AI CLI 연결」을 켜거나 고급 설정에 경로를 입력하세요.':result.reason==='server_login_required'?'공용 Codex 준비 완료 · 서버 PC 트레이 → 서버용 Codex 로그인에서 한 번 로그인하세요.':result.reason==='executable_access_denied'?'서버 실행 계정이 CLI 경로에 접근할 수 없습니다. 트레이 우클릭 → 「로컬 AI CLI 연결」을 한 번 켜 주세요 (Windows 비밀번호 불필요).':result.reason)||result.error_code||'연결을 확인하세요.');aiTestStatus.classList.remove('success');}if(result.cli_diagnostics){const d=result.cli_diagnostics;aiTestStatus.textContent+=' · 서버='+d.server_host+' · 계정='+d.server_account+' · v'+d.server_version;}}
  catch(e){aiTestStatus.textContent=e.message;setError(e.message);}finally{busy(false);}
 }
 async function performDiscovery(){
  busy(true);setError('');discoveryStatus.textContent='네이버 연결·폴더만 확인 중…';
  try{const result=await api('/settings/discover-mail','POST',payload());folderList.replaceChildren();for(const folder of result.folders||[])option(folderList,folder,folder);discoveryStatus.textContent=result.message+'\n메시지 전달은 「메일 수집 테스트」를 누르세요.';}
  catch(e){discoveryStatus.textContent=e.message;setError(e.message);}finally{busy(false);}
 }
 async function performMailCollection(){
  let request;
  try{request=payload();if(!request.settings.mail.subject_filter.replace(/[\s\u200b\ufeff]/g,''))throw new Error('제목 조건을 한 줄에 하나씩 입력하세요.');if(!request.settings.mail.recipient_usernames.length)throw new Error('메일 수신 사용자를 한 명 이상 선택하세요.');}
  catch(e){setError(e.message);return;}
  if(!confirm('화면에 입력한 제목 필터로 최근 메일을 다시 확인하고, 일치하는 제목과 본문을 선택한 사용자들의 개인 수신함으로 실제 전달합니다. 실행할까요?'))return;
  request.deliver=true;busy(true);setError('');const started=Date.now();
  const showWait=()=>{discoveryStatus.textContent='메일 수집 테스트 실행 중… '+Math.floor((Date.now()-started)/1000)+'초\n설치된 서버에서 로그인·메일 조회·메시지 생성을 확인합니다. 최대 약 80초가 걸릴 수 있습니다.';};showWait();const timer=setInterval(showWait,1000);
  try{const result=await api('/settings/collect-mail','POST',request);clearInterval(timer);
   const lines=['실행 서버 v'+result.version+' · 수동 수집 테스트', '설치 서버의 자동 전달: '+(result.automatic_enabled?'켜짐':'꺼짐'),'수신 사용자: '+(result.recipients||[]).join(', '),'단계: '+result.stage,result.message,...(result.steps||[])];
   for(const item of result.items||[])lines.push('UID '+item.uid+' · '+item.result+' · '+item.detail);
   lines.push('진단 결과에는 메일 원문·인증번호·비밀번호를 넣지 않습니다. 실제 내용은 각 사용자의 개인 수신함에서 확인하세요.');
   discoveryStatus.textContent=lines.join('\n');if(!result.ok)setError('진단 결과에서 실패 단계 또는 오류 항목을 확인하세요.');await refreshRooms();if(currentRoom?.kind==='auth')await reloadMessages();
  }catch(e){clearInterval(timer);discoveryStatus.textContent='수집 테스트 요청 실패: '+e.message;setError(e.message);}finally{clearInterval(timer);busy(false);}
 }
 modal.addEventListener('close', () => { clearInterval(mailStatusTimer); serviceAccountJSON = ''; refs['mail-password'].value = ''; for(const row of aiProviderRows)if(row.key)row.key.value=''; keyInput.value = ''; if (settingsModal === modal) settingsModal = null; modal.remove(); });
 activate(initialTab); modal.showModal();
}
async function waitForSettingsApply(revision) {
 for (let i=0;i<80;i++) { await new Promise(r => setTimeout(r,350)); try { const v=await api('/settings'); if (v.revision===revision&&!v.pending_apply&&!v.applying) return; } catch(e) { if (!currentUser) throw e; } }
 throw new Error('설정은 저장됐지만 적용 확인 시간이 지났습니다. 서버 상태를 확인하세요.');
}
$('settings-button').addEventListener('click', () => showSettings().catch(e => toast(e.message)));
