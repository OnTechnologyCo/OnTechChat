'use strict';

(function(){
 const HELP_SECTIONS=[
  {
   id:'start',
   tab:'처음 시작',
   badge:'START',
   title:'처음 시작하기',
   intro:'OnTech Chat은 가족·팀만의 프라이빗 서버에서 그룹 채팅, 실시간 위치 공유, 개인 인증함, AI 에이전트를 함께 사용하는 메신저입니다.',
   items:[
    {
     title:'1. 계정으로 로그인하기',
     tags:'로그인 아이디 비밀번호 초기계정 INITIAL-LOGIN 자동로그인',
     steps:[
      '처음 서버를 설치한 최고관리자는 서버 PC의 데이터 폴더(또는 설치 안내)에 생성된 INITIAL-LOGIN.txt에서 초기 아이디와 비밀번호를 확인해 로그인하세요.',
      '일반 사용자는 관리자가 「메뉴 · 설정 → 사용자 관리」에서 만들어 준 아이디와 임시 비밀번호로 로그인한 뒤, 「로그인 비밀번호 변경」에서 본인 비밀번호로 바꾸는 것을 권장합니다.',
      '한 번 로그인하면 직접 로그아웃하거나 비밀번호를 변경하기 전까지 PC·휴대전화 재부팅 후에도 로그인이 유지됩니다.'
     ]
    },
    {
     title:'2. Android 앱 설치 및 서버 연결',
     tags:'안드로이드 앱 플레이스토어 접속 주소 서버연결 푸시 알림',
     steps:[
      'Google Play 스토어에서 「OnTech Chat」 앱을 설치하고 실행합니다.',
      '서버 연결 화면에서 관리자에게 받은 서버 주소(예: https://도메인 또는 내부 주소)를 입력한 뒤 계정으로 로그인합니다.',
      '알림 권한을 허용하면 앱이 닫혀 있어도 새 메시지·개인 인증번호 푸시 알림을 받을 수 있습니다.'
     ]
    },
    {
     title:'3. 기본 화면 둘러보기',
     tags:'탭 친구 채팅 AI대화 메뉴 설정 화면구성',
     steps:[
      '하단 탭에서 「친구」, 「채팅」, 「AI 대화」를 오갈 수 있습니다.',
      '상단 우측 「☰ 메뉴 · 설정」에서 내 프로필 편집, 위치 공유 설정, 알림 수신 기기, 개인 인증함, 서버 설정(최고관리자)을 열 수 있습니다.',
      '상단 연결 표시가 「실시간 연결됨」이면 메시지와 상태가 즉시 동기화됩니다.'
     ]
    }
   ]
  },
  {
   id:'chat',
   tab:'채팅 · 파일',
   badge:'CHAT',
   title:'채팅 · 첨부파일 · 개인 인증함',
   intro:'1:1 대화, 그룹 채팅, 다양한 파일 전송, 자동 전달되는 개인 인증함을 간편하게 이용할 수 있습니다.',
   items:[
    {
     title:'1:1 대화와 그룹 대화방 만들기',
     tags:'1:1 그룹 채팅방 만들기 초대 상단고정 나가기',
     steps:[
      '1:1 대화: 「친구」 탭에서 친구를 누른 뒤 「1:1 대화」를 선택하세요(PC에서는 더블클릭도 가능).',
      '그룹 대화: 「채팅」 탭 상단 우측 「＋」 버튼을 눌러 방 이름과 참여할 친구를 선택합니다.',
      '대화방 목록을 길게 누르거나 우클릭하면 상단 고정, 대화방 정보, 대화방 삭제 메뉴가 열립니다.'
     ]
    },
    {
     title:'메시지 입력과 다양한 파일 첨부',
     tags:'엔터 줄바꿈 전송 버튼 파일 첨부 사진 동영상 문서 압축 드래그 붙여넣기',
     steps:[
      '입력창에서 Enter 키는 줄바꿈이며, 우측 파란 화살표(↑) 버튼을 눌러 메시지를 전송합니다.',
      '좌측 「＋」 버튼을 누르면 사진·동영상·음성·문서(PDF/Office/HWP)·압축/코드·모든 파일 등 원하는 종류를 골라 최대 10개까지 대기열에 올린 뒤 한 번에 전송할 수 있습니다.',
      'PC 브라우저에서는 파일을 대화창에 끌어다 놓거나(드래그 앤 드롭), 캡처 이미지를 Ctrl+V로 붙여넣어 바로 첨부할 수 있습니다.'
     ]
    },
    {
     title:'대화 삭제와 뒤로 가기 동작',
     tags:'대화삭제 기록삭제 뒤로가기 프라이버시',
     steps:[
      '채팅방 상단 「대화 삭제」는 내 화면과 내 이전 기록만 지우며, 상대방의 대화나 AI 작업공간 파일은 삭제하지 않습니다.',
      'Android 뒤로 가기는 「대화방 → 목록 → 앱 백그라운드」 순서로 동작하므로 실수로 로그아웃되거나 방에서 나가지는 일이 없습니다.'
     ]
    },
    {
     title:'개인 인증함 (메일 인증번호 자동 수신)',
     tags:'인증함 인증번호 메일 네이버 만료 3시간',
     steps:[
      '서버 관리자가 메일 수집을 연동해 두면 지정된 수신자의 「개인 인증함」으로 인증 메일이 자동 도착합니다.',
      '수신된 인증 내용은 본인에게만 보이며, 도착 후 기본 3시간(180분) 동안 보관된 뒤 자동으로 만료됩니다.'
     ]
    }
   ]
  },
  {
   id:'location',
   tab:'위치 공유',
   badge:'GPS',
   title:'위치 공유 · 이동 경로 확인',
   intro:'위치 공유는 기본 꺼짐 상태이며, 본인이 직접 허용을 켠 경우에만 안전하게 기록·공유됩니다.',
   items:[
    {
     title:'내 위치 조회 허용 켜기 / 끄기',
     tags:'위치 공유 허용 GPS 1분 48시간 이동경로 알림',
     steps:[
      '「메뉴 · 설정 → 내 위치 조회 허용 · 이동경로」에서 본인이 직접 켤 수 있습니다(기본값 꺼짐).',
      '허용을 켜면 Android 기기에서 1분 간격으로 위치를 기록해 최근 48시간 동안 보관하며, 등록된 친구들이 내 이동 경로를 조회할 수 있습니다.',
      '원할 때 같은 화면이나 Android 상태바 알림에서 기록을 즉시 중지하거나 저장된 이동 기록을 삭제할 수 있습니다.'
     ]
    },
    {
     title:'친구 이동 경로 지도에서 확인하기',
     tags:'친구 위치 지도 경로 시간 1시간 48시간',
     steps:[
      '「친구」 탭에서 친구 프로필을 열고 「이동 경로」 버튼을 누릅니다.',
      '기본 최근 1시간 경로가 지도에 표시되며, 상단 버튼으로 1·2·6·12·24·48시간 범위를 바로 전환하고 각 지점의 측정 시각과 마지막 위치를 확인할 수 있습니다.'
     ]
    }
   ]
  },
  {
   id:'ai',
   tab:'AI · 에이전트',
   badge:'AI',
   title:'AI 대화 · 에이전트 · 예약 작업',
   intro:'서버에 연결된 단일 AI와 대화하면서 웹 검색, 파일 분석, 친구·위치 확인, 예약 작업, 전용 브라우저 자동화까지 요청할 수 있습니다.',
   items:[
    {
     title:'AI 대화 시작 & 이름·아이콘 꾸미기',
     tags:'AI 온테크AI 프로필 이름 변경 아이콘 감정 상태메시지',
     steps:[
      '하단 「AI 대화」 탭에서 AI 카드를 눌러 대화를 시작하세요. 상단 프로필 영역을 누르면 AI의 현재 감정·상태·정체성·기억을 볼 수 있습니다.',
      '「이름 · 아이콘 · 상태 편집」에서 AI 이름, 프로필 사진, 상태메시지를 자유롭게 바꿀 수 있으며 모든 사용자에게 동일하게 반영됩니다(대화 내용과 개인 기억은 사용자별로 분리 보관).',
      '여러 사용자가 동시에 작업을 요청하면 AI가 실시간 상태를 알리고 순서대로 응답합니다.'
     ]
    },
    {
     title:'첨부파일 분석 · 실시간 진행 모니터링',
     tags:'AI 이미지 첨부 PDF 분석 진행로그 모니터링 경과시간 중지',
     steps:[
      'AI 채팅창에서도 「＋」 버튼으로 사진·PDF·문서·음성·동영상을 첨부해 내용 요약이나 분석을 요청할 수 있습니다.',
      '복잡한 작업이 진행될 때는 상단 상태 바에 실시간 경과 시간, 현재 단계·도구 횟수, 지금 수행 중인 작업이 표시됩니다.',
      '「진행 로그」 버튼을 누르면 단계별 작업 기록을 실시간으로 펼쳐 볼 수 있고, 「중지」 버튼으로 언제든 중단할 수 있습니다.'
     ]
    },
    {
     title:'나만의 주기적 · 예약 작업 등록',
     tags:'예약 주기 매일 매주 알림 스케줄 날씨 뉴스 요약',
     steps:[
      'AI에게 "매일 아침 9시에 오늘 날씨와 주요 뉴스 정리해줘" 또는 "매주 월요일 오전 10시에 주간 일정 체크해줘"처럼 자연어로 부탁하면 자동으로 예약 작업이 등록됩니다.',
      '등록된 예약은 AI 프로필 하단 「내 예약 · 주기적 작업」에서 확인·일시중지·재개·삭제할 수 있습니다.'
     ]
    },
    {
     title:'재사용 스킬(SKILL) · 개인 기억 직접 관리',
     tags:'스킬 skill 기억 메모리 memory 루프가드 보안 학습',
     steps:[
      '반복해서 쓰는 업무 절차나 보고서 양식은 AI에게 "앞으로 주간 보고서는 이 형식으로 weekly-report 스킬로 저장해줘"라고 알려두면 다음부터 자동으로 불러와 적용합니다(최고관리자는 전체 공용 스킬도 저장 가능).',
      'AI에게 "내 기억 보여줘", "내 선호 기억 수정해줘", "커피 취향 기억 지워줘"처럼 말해 개인 장기 기억을 직접 조회·수정·삭제할 수 있습니다.',
      '긴 에이전트 작업 중에는 무한 반복 차단(루프 가드), 외부 웹·MCP 프롬프트 인젝션 경고, 실행 트레이스 기반 신뢰도 학습이 자동으로 동작합니다.'
     ]
    },
    {
     title:'일반 채팅방 「AI 도움」 기능',
     tags:'AI도움 요약 답장초안 읽기전용',
     steps:[
      '1:1 또는 그룹 대화방 상단의 「AI 도움」 체크박스를 켜면 최근 대화를 AI가 읽기 전용으로 분석해 흐름 요약과 답장 초안을 제안해 줍니다.',
      '분석 결과는 나에게만 표시되며 AI가 내 대신 메시지를 자동 전송하지 않습니다.'
     ]
    }
   ]
  },
  {
   id:'admin',
   tab:'서버 · 관리자',
   badge:'ADMIN',
   title:'Windows 서버 · 트레이 · 관리자 설정',
   intro:'서버 PC 운영자와 최고관리자를 위한 설치·외부 접속·AI 연결·자동 업데이트 안내입니다.',
   items:[
    {
     title:'Windows 서버와 작업표시줄 트레이',
     tags:'트레이 서비스 시작 중지 재시작 로그 방화벽 포트',
     steps:[
      'OnTech Chat 서버는 Windows 서비스로 등록되어 PC 부팅 시 자동 실행됩니다. 트레이 아이콘을 닫아도 서버는 계속 동작합니다.',
      '트레이 아이콘을 더블클릭하면 채팅 화면이 열리고, 우클릭 메뉴에서 서버 설정 열기, 접속 주소 복사, 서버 시작/재시작/중지, 로그 보기, 방화벽·포트 설정을 바로 실행할 수 있습니다.'
     ]
    },
    {
     title:'외부 접속 · 자동 HTTPS 도메인 설정',
     tags:'HTTPS 도메인 인증서 포트포워딩 외부접속 공유기',
     steps:[
      '최고관리자로 로그인해 「메뉴 · 설정 → 서버 설정 → 외부 접속」에서 보유한 도메인과 이메일을 입력하면 HTTPS 인증서를 자동으로 발급·갱신합니다.',
      '외부(휴대전화 모바일 데이터 등)에서 접속하려면 공유기 포트포워딩과 서버 PC 트레이 우클릭 → 「방화벽·포트 설정」을 함께 확인하세요.'
     ]
    },
    {
     title:'AI 연결 · MCP 연동 및 AI 전용 브라우저 설정',
     tags:'AI설정 MCP 설치 연동 stdio http 도구 Antigravity Codex Claude OpenAI 브리지 전용브라우저 로그인',
     steps:[
      '「서버 설정 → AI 대화」에서 사용할 AI 연결(Antigravity CLI, Codex CLI, Claude CLI, OpenAI API)과 모델을 선택하고 연결 확인 후 저장합니다.',
      '「서버 설정 → MCP 연동」에서 추천 MCP(지식 메모리, 단계적 사고, 폴더 파일시스템, Context7 등)를 원클릭으로 설치하거나 원하는 npm 패키지·로컬 stdio·원격 HTTP MCP 서버를 연동해 AI 에이전트 도구로 즉시 사용할 수 있습니다(비밀 키/토큰 암호화 저장, 관리자 전용/전체 사용자 권한 설정 지원).',
      'Antigravity·Claude처럼 PC 사용자 로그인을 쓰는 CLI는 서버 PC 트레이 우클릭 → 「로컬 AI CLI 연결」이 켜져 있어야 합니다. Codex 공용 로그인은 트레이 「서버용 Codex 로그인…」을 사용합니다.',
      '웹사이트 로그인이 필요한 자동화 작업은 트레이 우클릭 → 「AI 전용 브라우저 열기 (로그인·인증)」에서 한 번 로그인해 두면 전용 프로필에 세션이 유지되어 이후 AI가 스스로 작업을 이어갈 수 있습니다.'
     ]
    },
    {
     title:'사용자 관리 & 서버 자동 업데이트',
     tags:'사용자추가 권한 관리자 비밀번호재설정 자동업데이트 GitHub',
     steps:[
      '「메뉴 · 설정 → 사용자 관리」에서 새 사용자를 추가하거나 사용 중지, 임시 비밀번호 재설정, 관리자 권한 부여를 할 수 있습니다.',
      '「서버 설정」의 자동 업데이트가 켜져 있으면 GitHub 최신 릴리즈를 주기적으로 확인해 자동 업데이트하며, 트레이 우클릭 → 「서버 업데이트 확인…」으로 즉시 확인할 수도 있습니다.'
     ]
    }
   ]
  },
  {
   id:'faq',
   tab:'자주 묻는 질문',
   badge:'FAQ',
   title:'자주 묻는 질문 · 문제 해결',
   intro:'처음 사용하거나 운영 중 자주 마주치는 상황과 해결 방법입니다.',
   items:[
    {
     title:'Q. 처음 로그인할 아이디와 비밀번호를 모르겠어요.',
     tags:'초기 비밀번호 분실 INITIAL-LOGIN 관리자',
     steps:[
      '서버를 직접 설치한 경우 서버 PC의 데이터 폴더에 있는 INITIAL-LOGIN.txt 파일을 확인하세요.',
      '초대받은 일반 사용자는 서버 관리자에게 계정 생성 또는 임시 비밀번호 재설정을 요청해 주세요.'
     ]
    },
    {
     title:'Q. Android 앱에서 서버에 연결되지 않아요.',
     tags:'연결 실패 서버 주소 포트 방화벽 진단',
     steps:[
      '서버 PC가 켜져 있는지, 작업표시줄 트레이 아이콘이 정상 실행(초록색) 상태인지 확인하세요.',
      '앱에 입력한 주소(https:// 포함)와 공유기 포트포워딩·Windows 방화벽 규칙을 확인하고, 앱 내 「메뉴 · 설정 → 연결 진단」에서 최근 오류 원인을 확인할 수 있습니다.'
     ]
    },
    {
     title:'Q. AI가 "로그인 필요" 또는 "로컬 AI CLI 브리지" 오류를 띄워요.',
     tags:'AI 오류 브리지 로그인 LocalService agy codex claude',
     steps:[
      '서버 PC 작업표시줄에 OnTech Chat 트레이가 실행 중인지 확인하고, 트레이 우클릭 → 「로컬 AI CLI 연결」이 체크되어 있는지 확인하세요.',
      '서버 PC의 현재 Windows 로그인 계정에서 해당 CLI(agy, claude 등)가 정상 로그인된 상태인지 확인한 뒤 「서버 설정 → AI 대화」에서 연결 확인을 눌러 보세요.'
     ]
    },
    {
     title:'Q. 채팅 입력창에서 Enter를 눌렀는데 메시지가 전송되지 않아요.',
     tags:'엔터 전송 줄내림 줄바꿈',
     steps:[
      '모바일과 PC 모두 긴 메시지를 편하게 작성할 수 있도록 Enter는 줄바꿈, 우측 파란 화살표(↑) 버튼이 전송으로 동작합니다.'
     ]
    },
    {
     title:'Q. 대화방을 삭제하면 상대방 기록도 같이 지워지나요?',
     tags:'대화방 삭제 상대방 복구',
     steps:[
      '아니요. 대화방 삭제는 요청한 내 계정의 목록과 이전 기록만 정리합니다. 상대방의 대화 기록은 그대로 유지되며, 새 메시지가 오면 목록에 다시 표시됩니다.'
     ]
    }
   ]
  }
 ];

 function openHelpGuide(initialTab='start'){
  const body=dialog('OnTech Chat 사용 도움말');
  const dlg=$('dialog');
  dlg.classList.add('help-dialog');
  const clearClass=()=>{dlg.classList.remove('help-dialog');dlg.removeEventListener('close',clearClass);};
  dlg.addEventListener('close',clearClass);

  let activeTab=HELP_SECTIONS.some(s=>s.id===initialTab)?initialTab:'start';
  let query='';

  const wrap=el('div','help-guide');
  const searchRow=el('div','help-search-row');
  const searchInput=el('input','help-search-input');
  searchInput.type='search';
  searchInput.placeholder='궁금한 기능 검색 (예: 로그인, 위치, AI, 브라우저, HTTPS)';
  searchInput.setAttribute('aria-label','도움말 검색');
  searchRow.append(searchInput);

  const tabs=el('div','help-tabs');
  tabs.setAttribute('role','tablist');
  const tabButtons=new Map();
  for(const sec of HELP_SECTIONS){
   const b=el('button','help-tab',sec.tab);
   b.type='button';
   b.setAttribute('role','tab');
   b.dataset.helpTab=sec.id;
   b.addEventListener('click',()=>{
    activeTab=sec.id;
    if(query){query='';searchInput.value='';}
    render();
   });
   tabButtons.set(sec.id,b);
   tabs.append(b);
  }

  const content=el('div','help-content');

  const quickBar=el('div','help-quick-actions');
  const buildQuickActions=()=>{
   quickBar.replaceChildren();
   if(!currentUser)return;
   const addQuick=(label,fn,cls='secondary')=>{
    const b=el('button',cls,label);
    b.type='button';
    b.addEventListener('click',()=>{
     dlg.close();
     Promise.resolve().then(fn).catch(e=>toast(e.message));
    });
    quickBar.append(b);
   };
   if(typeof openHistorySettings==='function')addQuick('위치 공유 설정 열기',()=>openHistorySettings());
   if(typeof isAIEnabled==='function'&&isAIEnabled()&&typeof showAIProfile==='function')addQuick('AI 프로필 · 예약 보기',()=>showAIProfile());
   if(currentUser.role==='superadmin'&&typeof showSettings==='function')addQuick('서버 설정 열기',()=>showSettings(),'primary');
   if(['admin','superadmin'].includes(currentUser.role)&&typeof showAdminV113==='function')addQuick('사용자 관리 열기',()=>showAdminV113());
  };

  const renderCard=(item,sectionBadge='')=>{
   const card=el('section','help-card');
   const head=el('div','help-card-head');
   if(sectionBadge)head.append(el('span','help-card-badge',sectionBadge));
   head.append(el('h4','',item.title));
   card.append(head);
   const list=el('ul','help-steps');
   for(const s of item.steps){
    list.append(el('li','',s));
   }
   card.append(list);
   return card;
  };

  const render=()=>{
   const q=query.trim().toLocaleLowerCase();
   for(const [id,btn] of tabButtons.entries()){
    const sel=!q&&id===activeTab;
    btn.classList.toggle('active',sel);
    btn.setAttribute('aria-selected',String(sel));
   }
   content.replaceChildren();
   if(q){
    let count=0;
    for(const sec of HELP_SECTIONS){
     for(const item of sec.items){
      const hay=[sec.tab,sec.title,item.title,item.tags,...item.steps].join(' ').toLocaleLowerCase();
      if(hay.includes(q)){
       content.append(renderCard(item,sec.tab));
       count++;
      }
     }
    }
    if(!count){
     content.append(el('p','help-empty','「'+query.trim()+'」에 해당하는 도움말 항목이 없습니다. 다른 키워드(로그인, 첨부, 위치, AI, 서버 등)로 검색해 보세요.'));
    }
    return;
   }
   const sec=HELP_SECTIONS.find(s=>s.id===activeTab)||HELP_SECTIONS[0];
   const hero=el('div','help-section-hero');
   hero.append(el('span','help-hero-badge',sec.badge),el('h3','',sec.title),el('p','',sec.intro));
   content.append(hero);
   for(const item of sec.items){
    content.append(renderCard(item));
   }
  };

  searchInput.addEventListener('input',()=>{
   query=searchInput.value;
   render();
  });

  buildQuickActions();
  wrap.append(searchRow,tabs,content);
  if(quickBar.children.length)wrap.append(quickBar);
  body.append(wrap);
  render();
 }

 window.openHelpGuide=openHelpGuide;

 document.addEventListener('DOMContentLoaded',()=>{
  $('login-help-button')?.addEventListener('click',()=>openHelpGuide('start'));
  $('welcome-help-button')?.addEventListener('click',()=>openHelpGuide('start'));
  $('help-guide-button')?.addEventListener('click',()=>openHelpGuide('start'));
  const params=new URLSearchParams(location.search);
  if(params.get('help')==='1'){
   const tab=params.get('tab')||'start';
   setTimeout(()=>openHelpGuide(tab),120);
  }
 });
})();
