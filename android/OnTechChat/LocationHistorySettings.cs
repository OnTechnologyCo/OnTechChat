using Android.App;
using Android.Content;
using Android.Content.PM;
using Android.Graphics;
using Android.Graphics.Drawables;
using Android.OS;
using Android.Provider;
using Android.Views;
using Android.Widget;
using TTask=System.Threading.Tasks.Task;
namespace OnTechChat;
public sealed partial class MainActivity
{
 private bool preparingHistory;
 private string historyConnectionError = "";
 internal void OpenHistoryNotificationSettings()=>Run(()=>{LocationHistoryNotification.OpenSettings(this);return TTask.CompletedTask;});
 private bool HasBackgroundLocationPermission()=>!OperatingSystem.IsAndroidVersionAtLeast(29)||CheckSelfPermission(Android.Manifest.Permission.AccessBackgroundLocation)==Permission.Granted;
 private bool IsBatteryUnrestricted()=>GetSystemService(PowerService) is PowerManager pm&&pm.IsIgnoringBatteryOptimizations(PackageName!);
 private void OpenAppPermissionSettings()
 {
  var intent=new Intent(Settings.ActionApplicationDetailsSettings,Android.Net.Uri.Parse("package:"+PackageName));
  StartActivity(intent);
 }
 private void OpenBatteryOptimizationSettings()
 {
  try
  {
   using var intent=new Intent(Settings.ActionIgnoreBatteryOptimizationSettings);
   StartActivity(intent);
  }
  catch { OpenAppPermissionSettings(); }
 }
 private TextView BuildStatusChip(string label,bool ok)
 {
  var chip=new TextView(this){Text=label,TextSize=12};
  chip.SetTextColor(ok?Color.Rgb(15,118,110):Color.Rgb(180,83,9));
  chip.SetPadding(Dp(12),Dp(8),Dp(12),Dp(8));
  var bg=new GradientDrawable();
  bg.SetColor(ok?Color.Rgb(240,253,250):Color.Rgb(255,251,235));
  bg.SetCornerRadius(Dp(10));
  bg.SetStroke(Dp(1),ok?Color.Rgb(153,246,228):Color.Rgb(253,230,138));
  chip.Background=bg;
  return chip;
 }
 private Button BuildRoundedAction(string text,Color fill,Color ink,Color? stroke=null)
 {
  var btn=new Button(this){Text=text,TextSize=13};
  btn.SetAllCaps(false);
  btn.SetTextColor(ink);
  btn.SetPadding(Dp(14),Dp(10),Dp(14),Dp(10));
  var bg=new GradientDrawable();
  bg.SetColor(fill);
  bg.SetCornerRadius(Dp(12));
  if(stroke is {} s)bg.SetStroke(Dp(1),s);
  btn.Background=bg;
  return btn;
 }
 internal void ShowLocationHistorySettings()
 {
  var s=SecureState.Read();
  if(s.Session is not {Active:true}){Notice("로그인 후 사용할 수 있습니다.");return;}
  var scroll=new ScrollView(this);
  var box=new LinearLayout(this){Orientation=Orientation.Vertical};
  box.SetPadding(Dp(20),Dp(12),Dp(20),Dp(16));
  scroll.AddView(box);

  var toggleCard=new LinearLayout(this){Orientation=Orientation.Vertical};
  toggleCard.SetPadding(Dp(14),Dp(12),Dp(14),Dp(12));
  var cardBg=new GradientDrawable();
  cardBg.SetColor(Color.Rgb(248,250,252));
  cardBg.SetCornerRadius(Dp(14));
  cardBg.SetStroke(Dp(1),Color.Rgb(226,232,240));
  toggleCard.Background=cardBg;
  var enabled=new Switch(this){Text="내 위치 조회 허용 · GPS 1분 기록",Checked=s.LocationSharingEnabled,TextSize=15};
  enabled.SetTypeface(Typeface.DefaultBold,TypefaceStyle.Bold);
  enabled.SetTextColor(Color.Rgb(15,23,42));
  toggleCard.AddView(enabled);
  var liveStatus=new TextView(this){Text=LocationHistoryService.Status+(historyConnectionError.Length>0?"\n"+historyConnectionError:"")+" · 미전송 "+s.HistoryQueue.Count+"개"+(s.HistoryDeletePending||s.HistoryRevokePending?"\n서버 중지/삭제 반영 대기":""),TextSize=12};
  liveStatus.SetTextColor(Color.Rgb(71,85,105));
  liveStatus.SetPadding(0,Dp(6),0,0);
  toggleCard.AddView(liveStatus);
  box.AddView(toggleCard,new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(12)});

  bool bgOk=HasBackgroundLocationPermission();
  bool batOk=IsBatteryUnrestricted();
  box.AddView(BuildStatusChip(bgOk?"✓ 백그라운드 위치 권한: 항상 허용됨":"! 백그라운드 위치 권한 필요: 설정에서 '항상 허용'을 선택하세요",bgOk),new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(8)});
  box.AddView(BuildStatusChip(batOk?"✓ 배터리 최적화: 제한 해제됨 (백그라운드 유지)":"! 배터리 절전 제한 중: 꺼짐 방지를 위해 '제한 없음'을 권장합니다",batOk),new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(8)});
  box.AddView(BuildStatusChip(LocationHistoryNotification.DisplayStatus(this),true),new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(12)});

  var bgBtn=BuildRoundedAction("위치 권한 '항상 허용' 설정 열기",Color.Rgb(239,246,255),Color.Rgb(29,78,216),Color.Rgb(191,219,254));
  var batBtn=BuildRoundedAction("배터리 제한 해제 설정 열기",Color.Rgb(239,246,255),Color.Rgb(29,78,216),Color.Rgb(191,219,254));
  var alerts=BuildRoundedAction("GPS 알림 숨기기 · 표시 설정",Color.Rgb(241,245,249),Color.Rgb(30,41,59),Color.Rgb(203,213,225));
  var delete=BuildRoundedAction("내 모든 이동 기록 삭제",Color.Rgb(254,242,242),Color.Rgb(185,28,28),Color.Rgb(254,202,202));

  if(!bgOk)box.AddView(bgBtn,new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(8)});
  if(!batOk)box.AddView(batBtn,new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(8)});
  box.AddView(alerts,new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(10)});

  var desc=new TextView(this){Text="• 켜 두면 1분 간격으로 위치를 기록하고 최근 48시간 보관합니다.\n• 재부팅·앱 업데이트·백그라운드 전환 뒤에도 자동으로 유지됩니다.\n• 화면이 꺼져도 끊기지 않으려면 위치 권한 '항상 허용'과 배터리 '제한 없음'을 설정하세요.\n• 인터넷이 끊겨도 기기에 암호화 보관했다가 연결 시 자동 전송합니다.",TextSize=12};
  desc.SetTextColor(Color.Rgb(100,116,139));
  desc.SetLineSpacing(Dp(3),1f);
  box.AddView(desc,new LinearLayout.LayoutParams(-1,-2){BottomMargin=Dp(12)});
  box.AddView(delete,new LinearLayout.LayoutParams(-1,-2));

  delete.Click+=(_,_)=>new AlertDialog.Builder(this)!.SetTitle("이동 기록 삭제")!.SetMessage("이 계정의 모든 기기 기록을 삭제하고 위치 조회 허용을 끕니다. 연결 전에는 서버 삭제가 대기됩니다. 복구할 수 없습니다.")!.SetNegativeButton("취소",(_,_)=>{})!.SetPositiveButton("삭제",(_,_)=>{LocationHistoryService.Pause(this,true);Run(async()=>{await LocationHistoryService.SyncAsync();Notice(LocationHistoryService.Status);});})!.Show();
  var dialog=new AlertDialog.Builder(this)!.SetTitle("내 위치 조회 허용 · 이동경로")!.SetView(scroll)!.SetNegativeButton("닫기",(_,_)=>{})!
   .SetPositiveButton("적용",(_,_)=>Run(async()=>{
    if(!enabled.Checked){LocationHistoryService.Pause(this);await LocationHistoryService.SyncAsync();Notice("위치 기록과 친구 조회를 중지했습니다.");return;}
    bool needsDisclosure=!SecureState.Read().LocationSharingEnabled||!HasBackgroundLocationPermission();
    if(needsDisclosure){
     bool consent=await ConfirmAsync(
      "위치 데이터 수집 및 이용 안내",
      "온테크 채팅은 앱이 닫혀 있거나 사용 중이 아닐 때도 백그라운드에서 위치 데이터를 수집하여 '1분 간격 GPS 이동 경로 기록'과 '허용한 친구의 위치 조회' 기능을 지원합니다.\n\n• 수집된 위치는 최근 48시간만 암호화 보관되며 이후 자동 삭제됩니다.\n• 광고나 제3자 추적 목적으로 사용하지 않습니다.\n• 거부해도 채팅과 AI 대화는 정상적으로 이용할 수 있습니다.",
      "동의하고 계속",
      Lifetime.Token);
     if(!consent){Notice("위치 데이터 수집에 동의하지 않아 활성화하지 않았습니다.");return;}
    }
    if(!HistoryPermissions())return;
    if(!SecureState.Read().LocationSharingEnabled){await PushCoordinator.RefreshAsync(true);await SaveLocationSharingAsync();}
    await EnableHistoryFromSharingAsync();
    PromptBackgroundLocationIfNeeded();
   }))!.Create()!;
  bgBtn.Click+=(_,_)=>{dialog.Dismiss();OpenAppPermissionSettings();};
  batBtn.Click+=(_,_)=>{dialog.Dismiss();OpenBatteryOptimizationSettings();};
  alerts.Click+=(_,_)=>{dialog.Dismiss();OpenHistoryNotificationSettings();};
  dialog.Show();
 }
 private void PromptBackgroundLocationIfNeeded()
 {
  if(HasBackgroundLocationPermission()||destroyed||!resumed)return;
  if(OperatingSystem.IsAndroidVersionAtLeast(30))
  {
   new AlertDialog.Builder(this)!.SetTitle("백그라운드 위치 '항상 허용' 안내")!
    .SetMessage("화면이 꺼지거나 앱을 닫은 뒤에도 GPS 기록이 꺼지지 않게 하려면 위치 권한을 '항상 허용'으로 변경해 주세요.")!
    .SetNegativeButton("나중에",(_,_)=>{})!
    .SetPositiveButton("권한 설정 열기",(_,_)=>OpenAppPermissionSettings())!.Show();
  }
  else if(OperatingSystem.IsAndroidVersionAtLeast(29))
  {
   RequestPermissions([Android.Manifest.Permission.AccessBackgroundLocation],LocationPermissionRequest);
  }
 }
 private bool HistoryPermissions()
 {
  if(CheckSelfPermission(Android.Manifest.Permission.AccessFineLocation)!=Permission.Granted&&CheckSelfPermission(Android.Manifest.Permission.AccessCoarseLocation)!=Permission.Granted){RequestPermissions([Android.Manifest.Permission.AccessFineLocation,Android.Manifest.Permission.AccessCoarseLocation],LocationPermissionRequest);Notice("위치 권한을 허용하면 이동 기록을 시작할 수 있습니다.");return false;}
  return true;
 }
 private async TTask EnableHistoryFromSharingAsync()
 {
  if(preparingHistory||!resumed||destroyed)return;preparingHistory=true;
  try{
   var s=SecureState.Read();if(s.Session is not {Active:true} session||!s.LocationSharingEnabled||s.LocationSharingAccount!=NotificationPolicy.AccountKey(session))return;
   if(LocationHistoryPolicy.CanRecord(s)){LocationHistoryService.Start(this);return;}
   if(s.HistoryRevokePending||s.HistoryDeletePending||!HistoryPermissions())return;
   await PushCoordinator.RefreshAsync(true);s=SecureState.Read();
   using var api=new ChatApi(new Uri(session.Origin),session.Token);
   var grant=await api.JsonAsync("/api/devices/"+s.DeviceId+"/location-sharing",HttpMethod.Get,ct:Lifetime.Token);
   if(!grant.GetProperty("enabled").GetBoolean()||grant.GetProperty("revision").GetString()!=s.LocationGrantRevision){LocationShareService.DisableLocally(this,false);return;}
   var info=await api.JsonAsync("/api/devices/"+s.DeviceId+"/location-history",HttpMethod.Patch,new{enabled=true,share_with_friends=true,follow_sharing=true,interval_seconds=60,confirmed=true},Lifetime.Token);
   bool saved=false;SecureState.Update(v=>{if(v.Session?.Token!=session.Token||!v.LocationSharingEnabled)return;LocationHistoryPolicy.Clear(v);v.HistoryAccount=NotificationPolicy.AccountKey(session);v.HistoryRevision=info.GetProperty("revision").GetString()??"";v.HistoryEnabled=true;v.HistoryShare=true;saved=true;});
   if(saved){LocationHistoryService.Start(this);Notice("위치 조회 허용에 따라 1분 간격 기록을 시작했습니다. 최근 48시간 보관합니다.");}
  }finally{preparingHistory=false;}
 }
 internal async TTask ResumeHistoryAsync()
 {
  try{
   // 미반영 중지 요청을 먼저 직렬화해 Sync/Enable과 경합하지 않게 합니다.
   await LocationShareService.SyncPendingRevocationAsync();
   var s=SecureState.Read();if(s.HistoryAccount!=""&&!LocationHistoryPolicy.Belongs(s)){LocationHistoryService.Forget(this);return;}
   if(s.HistoryEnabled&&!s.LocationSharingEnabled){LocationHistoryService.Pause(this);}
   await LocationHistoryService.SyncAsync();
   if(resumed&&!destroyed)await EnableHistoryFromSharingAsync();
   historyConnectionError = "";
  }catch{historyConnectionError = "위치 기록 연결 대기 · 서버 연결 후 다시 시도합니다.";}
 }
}
