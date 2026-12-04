using Android.Content;
using TTask=System.Threading.Tasks.Task;
namespace OnTechChat;
public sealed partial class MainActivity
{
 private bool checkingUpdate=>false;
 internal void BeginUpdateCheck()=>Run(()=>CheckUpdateAsync(true));
 internal void UpdatePageStarted(){}
 internal void UpdatePageFailed(){}
 internal void UpdatePageFinished(string? url){}
 internal void QueueUpdateCheck(){}
 private TTask CheckUpdateAsync(bool manual){
  if(!manual)return TTask.CompletedTask;
  try{StartActivity(new Intent(Intent.ActionView,Android.Net.Uri.Parse("market://details?id="+PackageName)));}
  catch(ActivityNotFoundException){StartActivity(new Intent(Intent.ActionView,Android.Net.Uri.Parse("https://play.google.com/store/apps/details?id="+PackageName)));}
  Notice("Google Play 스토어에서 최신 업데이트를 확인합니다.");
  return TTask.CompletedTask;
 }
 private void ResumeUpdateInstall(){}
}
