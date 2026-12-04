using Android.App;
using Android.Content;

namespace OnTechChat;

// 재부팅·앱 업데이트 후 사용자가 켜 둔 GPS 이동 기록을 자동으로 재개합니다.
[BroadcastReceiver(Name = "com.ontechdev.chat.LocationHistoryBootReceiver", Enabled = true, Exported = true)]
[IntentFilter([Intent.ActionBootCompleted, Intent.ActionMyPackageReplaced])]
public sealed class LocationHistoryBootReceiver : BroadcastReceiver
{
    public override void OnReceive(Context? context, Intent? intent)
    {
        if (context is null) return;
        string? action = intent?.Action;
        if (action != Intent.ActionBootCompleted && action != Intent.ActionMyPackageReplaced) return;
        LocationHistoryService.Start(context.ApplicationContext ?? context);
    }
}

// Doze 모드·백그라운드 절전 중에도 1분 간격 GPS 기록이 멈추지 않도록 깨웁니다.
[BroadcastReceiver(Name = "com.ontechdev.chat.LocationHistoryWakeReceiver", Enabled = true, Exported = false)]
public sealed class LocationHistoryWakeReceiver : BroadcastReceiver
{
    public override void OnReceive(Context? context, Intent? intent)
    {
        if (context is null) return;
        LocationHistoryService.Start(context.ApplicationContext ?? context, LocationHistoryService.ActionTick);
    }
}
