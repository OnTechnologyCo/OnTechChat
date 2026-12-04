using Android.App;
using Android.Content;
using Android.Content.PM;
using Android.OS;
using OperationCanceledException=System.OperationCanceledException;
using System.Net;
using TTask=System.Threading.Tasks.Task;
namespace OnTechChat;
[Service(Name="com.ontechdev.chat.LocationHistoryService",Exported=false,ForegroundServiceType=ForegroundService.TypeLocation)]
public sealed class LocationHistoryService:Service
{
 private const string Channel=LocationHistoryNotification.Channel;
 private const int NoticeID=4303;
 private const int WakeAlarmRequestCode=4306;
 internal const string ActionTick="com.ontechdev.chat.LOCATION_HISTORY_TICK";
 private static LocationHistoryService? instance;
 private static readonly SemaphoreSlim SyncGate=new(1,1);
 private CancellationTokenSource? lifetime;
 private SemaphoreSlim? wakeSignal;
 public static string Status {get;private set;}="기록 중지";
 public static bool IsRunning=>instance is {lifetime:{IsCancellationRequested:false}};
 public static void PrepareNotificationChannel(Context context)=>LocationHistoryNotification.Prepare(context);
 public override IBinder? OnBind(Intent? intent)=>null;
 public override void OnCreate(){base.OnCreate();instance=this;}
 public static void Start(Context context,string? action=null)
 {
  LocalState state;
  try{state=SecureState.Read();}catch{return;}
  if(!LocationHistoryPolicy.CanRecord(state))return;
  if(IsRunning&&action!=ActionTick)return;
  try {
   using var intent=new Intent(context,typeof(LocationHistoryService));
   if(!string.IsNullOrEmpty(action))intent.SetAction(action);
   context.StartForegroundService(intent);
  }
  catch {
   // 일시적 백그라운드 실행 제한으로 HistoryEnabled를 끄지 않고 재시도 상태를 유지합니다.
   Status="Android 백그라운드 제한 · 잠시 후 재시도 또는 앱에서 유지됩니다.";
   ScheduleWakeAlarm(context,65);
  }
 }
 internal static void ScheduleWakeAlarm(Context context,int delaySeconds)
 {
  try {
   if(context.GetSystemService(AlarmService) is not AlarmManager alarms)return;
   using var intent=new Intent(context,typeof(LocationHistoryWakeReceiver)).SetAction(ActionTick);
   var pi=PendingIntent.GetBroadcast(context,WakeAlarmRequestCode,intent,PendingIntentFlags.UpdateCurrent|PendingIntentFlags.Immutable);
   long triggerAt=SystemClock.ElapsedRealtime()+Math.Clamp(delaySeconds,3,300)*1000L;
   alarms.SetAndAllowWhileIdle(AlarmType.ElapsedRealtimeWakeup,triggerAt,pi!);
  }catch{}
 }
 internal static void CancelWakeAlarm(Context context)
 {
  try {
   if(context.GetSystemService(AlarmService) is not AlarmManager alarms)return;
   using var intent=new Intent(context,typeof(LocationHistoryWakeReceiver)).SetAction(ActionTick);
   var pi=PendingIntent.GetBroadcast(context,WakeAlarmRequestCode,intent,PendingIntentFlags.NoCreate|PendingIntentFlags.Immutable);
   if(pi is not null){alarms.Cancel(pi);pi.Cancel();}
  }catch{}
 }
 public override StartCommandResult OnStartCommand(Intent? intent,StartCommandFlags flags,int startId)
 {
  if(intent?.Action=="stop"){CancelWakeAlarm(this);Pause(this);_ = SyncAsync();return StartCommandResult.NotSticky;}
  LocalState state;
  try{state=SecureState.Read();}
  catch{
   Status="상태 확인 대기 · 잠시 후 다시 시도합니다.";
   ScheduleWakeAlarm(this,30);
   StopSelf();
   return StartCommandResult.Sticky;
  }
  if(!LocationHistoryPolicy.CanRecord(state)){CancelWakeAlarm(this);StopSelf();return StartCommandResult.NotSticky;}
  if(lifetime is {IsCancellationRequested:false}) {
   if(intent?.Action==ActionTick){try{wakeSignal?.Release();}catch{}}
   return StartCommandResult.Sticky;
  }
  try {
   PrepareNotificationChannel(this);
   using var open=new Intent(this,typeof(MainActivity));var openPI=PendingIntent.GetActivity(this,4303,open,PendingIntentFlags.UpdateCurrent|PendingIntentFlags.Immutable);
   using var stop=new Intent(this,typeof(LocationHistoryService)).SetAction("stop");var stopPI=PendingIntent.GetService(this,4304,stop,PendingIntentFlags.UpdateCurrent|PendingIntentFlags.Immutable);
   using var hide=LocationHistoryNotification.SettingsIntent(this);var hidePI=PendingIntent.GetActivity(this,4305,hide,PendingIntentFlags.UpdateCurrent|PendingIntentFlags.Immutable);
   var builder=new Notification.Builder(this,Channel).SetSmallIcon(Resource.Drawable.ic_notification)!.SetContentTitle("GPS 이동 기록 중")!.SetContentText("1분 간격 · 48시간 보관 · 알림만 숨길 수 있습니다.")!.SetContentIntent(openPI)!.SetOngoing(true).SetOnlyAlertOnce(true).SetShowWhen(false).SetLocalOnly(true).SetVisibility(NotificationVisibility.Private);
   builder.AddAction(new Notification.Action.Builder(null,"GPS 알림 숨기기",hidePI).Build());
   builder.AddAction(new Notification.Action.Builder(null,"기록 중지",stopPI).Build());
   var notification=builder.Build();
   if(OperatingSystem.IsAndroidVersionAtLeast(29))StartForeground(NoticeID,notification,ForegroundService.TypeLocation);
   else StartForeground(NoticeID,notification);
   lifetime=new();wakeSignal=new(0,1);
   ScheduleWakeAlarm(this,65);
   _ = RecordLoop(lifetime.Token);
  }catch{
   // OS 백그라운드 제한이나 권한 대기 시 설정 자체를 지우지 않고 재시도합니다.
   Status="위치 권한('항상 허용') 또는 백그라운드 제한을 확인하세요.";
   ScheduleWakeAlarm(this,65);
   StopSelf();
   return StartCommandResult.NotSticky;
  }
  return StartCommandResult.Sticky;
 }
 public override void OnTaskRemoved(Intent? rootIntent)
 {
  base.OnTaskRemoved(rootIntent);
  try{if(LocationHistoryPolicy.CanRecord(SecureState.Read()))ScheduleWakeAlarm(this,3);}catch{}
 }
 public static void Pause(Context context,bool delete=false)
 {
  CancelWakeAlarm(context);
  LocationShareService.DisableLocally(context,true);_ = LocationShareService.SyncPendingRevocationAsync();
  SecureState.Update(s=>{if(s.Session is {Active:true} login)s.HistoryAccount=NotificationPolicy.AccountKey(login);s.HistoryEnabled=false;s.HistoryShare=false;s.HistoryQueue.Clear();s.HistoryRevokePending=true;s.HistoryDeletePending|=delete;});
  instance?.lifetime?.Cancel();context.StopService(new Intent(context,typeof(LocationHistoryService)));Status=delete?"삭제 요청 대기":"기록 중지";
 }
 public static void Forget(Context context)
 {
  CancelWakeAlarm(context);
  instance?.lifetime?.Cancel();context.StopService(new Intent(context,typeof(LocationHistoryService)));
  SecureState.Update(s=>{LocationHistoryPolicy.Clear(s);s.HistoryAccount="";s.HistoryRevokePending=false;s.HistoryDeletePending=false;});Status="기록 중지";
 }
 public override void OnDestroy()
 {
  lifetime?.Cancel();lifetime?.Dispose();lifetime=null;
  wakeSignal?.Dispose();wakeSignal=null;
  if(ReferenceEquals(instance,this))instance=null;
  try{StopForeground(StopForegroundFlags.Remove);}catch{}
  try{if(LocationHistoryPolicy.CanRecord(SecureState.Read()))ScheduleWakeAlarm(this,10);else CancelWakeAlarm(this);}catch{}
  base.OnDestroy();
 }
 private PowerManager.WakeLock? AcquireCycleWakeLock()
 {
  try {
   if(GetSystemService(PowerService) is not PowerManager power)return null;
   var wl=power.NewWakeLock(WakeLockFlags.Partial,"OnTechChat:LocationHistory");
   wl?.Acquire(45_000);
   return wl;
  }catch{return null;}
 }
 private async TTask RecordLoop(CancellationToken ct)
 {
  try {
   while(!ct.IsCancellationRequested) {
    int wait=60;
    try {
     var s=SecureState.Read();if(!LocationHistoryPolicy.CanRecord(s))break;
     if(CheckSelfPermission(Android.Manifest.Permission.AccessFineLocation)!=Permission.Granted&&CheckSelfPermission(Android.Manifest.Permission.AccessCoarseLocation)!=Permission.Granted){
      Status="위치 권한이 해제되었습니다 · 앱에서 위치 권한을 다시 허용하세요.";
      ScheduleWakeAlarm(this,65);
      await WaitNextCycleAsync(60,ct);
      continue;
     }
     using var wake=AcquireCycleWakeLock();
     try {
      await SyncAsync(ct);
      s=SecureState.Read();if(!LocationHistoryPolicy.CanRecord(s))break;
      string revision=s.HistoryRevision;
      long nowSec=DateTimeOffset.UtcNow.ToUnixTimeSeconds();
      long elapsed=nowSec-s.HistoryLastCaptured;
      if(elapsed<0||elapsed>=LocationHistoryPolicy.IntervalSeconds) {
       try {
        using var sample=CancellationTokenSource.CreateLinkedTokenSource(ct);sample.CancelAfter(TimeSpan.FromSeconds(30));
        var fix=await LocationShareService.MeasureHistoryFixAsync(this,sample.Token);
        SecureState.Update(v=>{LocationHistoryPolicy.Add(v,fix,revision,DateTimeOffset.UtcNow.ToUnixTimeSeconds());});
        Status="최근 측정 "+DateTimeOffset.FromUnixTimeSeconds(fix.CapturedAt).ToLocalTime().ToString("HH:mm:ss");
       }catch(OperationCanceledException)when(ct.IsCancellationRequested){break;}catch{Status="GPS 측정 대기 · 실내/위치 설정을 확인하세요.";}
      }
      await SyncAsync(ct);
      var last=SecureState.Read().HistoryLastCaptured;
      wait=(int)Math.Clamp(last+60-DateTimeOffset.UtcNow.ToUnixTimeSeconds(),5,60);
     }finally{try{if(wake is {IsHeld:true})wake.Release();}catch{}}
    }catch(OperationCanceledException)when(ct.IsCancellationRequested){break;}
    catch{
     Status="GPS 일시 대기 · 자동으로 재시도합니다.";
     wait=20;
    }
    ScheduleWakeAlarm(this,wait+5);
    await WaitNextCycleAsync(wait,ct);
   }
  }catch(OperationCanceledException){}finally{StopSelf();}
 }
 private async TTask WaitNextCycleAsync(int seconds,CancellationToken ct)
 {
  var signal=wakeSignal;
  if(signal is null){await TTask.Delay(TimeSpan.FromSeconds(seconds),ct);return;}
  while(signal.CurrentCount>0)await signal.WaitAsync(0,ct);
  await signal.WaitAsync(TimeSpan.FromSeconds(seconds),ct);
 }
 public static async TTask SyncAsync(CancellationToken ct=default)
 {
  if(!await SyncGate.WaitAsync(0,ct))return;
  string syncToken="",syncRevision="";
  bool StillCurrent(){var v=SecureState.Read();return v.Session?.Token==syncToken&&v.HistoryRevision==syncRevision;}
  try {
   var s=SecureState.Update(v=>LocationHistoryPolicy.Prune(v,DateTimeOffset.UtcNow.ToUnixTimeSeconds()));
   if(!LocationHistoryPolicy.Belongs(s)||s.Session is not {Active:true} session)return;
   syncToken=session.Token;syncRevision=s.HistoryRevision;
   using var api=new ChatApi(new Uri(session.Origin),session.Token);
   using var deadline=CancellationTokenSource.CreateLinkedTokenSource(ct);deadline.CancelAfter(TimeSpan.FromSeconds(20));
   if(s.HistoryDeletePending||s.HistoryRevokePending) {
    if(s.HistoryDeletePending)await api.JsonAsync("/api/location-history",HttpMethod.Delete,ct:deadline.Token);
    else await api.JsonAsync("/api/devices/"+s.DeviceId+"/location-history",HttpMethod.Patch,new{enabled=false},deadline.Token);
    SecureState.Update(v=>{if(v.Session?.Token==session.Token&&v.HistoryRevision==s.HistoryRevision){v.HistoryRevokePending=false;v.HistoryDeletePending=false;v.HistoryRevision="";}});
    Status="기록 중지 · 서버 반영 완료";return;
   }
   if(!s.HistoryEnabled)return;
   var info=await api.JsonAsync("/api/devices/"+s.DeviceId+"/location-history",HttpMethod.Get,ct:deadline.Token);
   if(!info.GetProperty("enabled").GetBoolean()||info.GetProperty("revision").GetString()!=s.HistoryRevision){if(StillCurrent()){Forget(Android.App.Application.Context);LocationShareService.DisableLocally(Android.App.Application.Context,false);Status="서버에서 위치 조회/기록이 중지되었습니다.";}return;}
   for(int n=0;n<30;n++) {
    var current=SecureState.Read();if(!LocationHistoryPolicy.CanRecord(current)||current.HistoryRevision!=s.HistoryRevision||current.Session?.Token!=session.Token)return;
    var batch=current.HistoryQueue.Take(100).ToArray();if(batch.Length==0)break;
    await api.JsonAsync("/api/devices/"+s.DeviceId+"/location-history",HttpMethod.Post,new{revision=s.HistoryRevision,points=batch},deadline.Token);
    var ids=batch.Select(p=>p.Id).ToHashSet();
    SecureState.Update(v=>{if(v.Session?.Token==session.Token&&v.HistoryRevision==s.HistoryRevision){v.HistoryQueue.RemoveAll(p=>ids.Contains(p.Id));v.HistoryLastSynced=DateTimeOffset.UtcNow.ToUnixTimeSeconds();}});
   }
  }catch(ApiException e)when(LocationHistoryPolicy.ShouldDisableOnApiError(e.Status,e.Code)){if(StillCurrent()){Forget(Android.App.Application.Context);LocationShareService.DisableLocally(Android.App.Application.Context,false);Status="인증 또는 위치 조회 설정이 변경되었습니다.";}}
  catch(OperationCanceledException){}
  catch(ApiException e){Status=e.Status==HttpStatusCode.TooManyRequests?"서버 보관/전송 한도 · 기기에 보관 후 재시도":"서버 응답 대기 · 기기에 보관 후 재전송";}
  catch{Status="서버 미연결 · 기기에 보관 후 재전송";}
  finally{SyncGate.Release();}
 }
}
