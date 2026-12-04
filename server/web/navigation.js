// Called by Android back navigation; false means the app is at its main screen.
function ontechNavigateBack(){
 const settings=document.querySelector('#settings-dialog[open]');
 if(settings){closeSettings();switchTab('friends');history.replaceState({tab:'friends'},'','/');return true;}
 const dialog=document.querySelector('dialog[open]');
 if(dialog){dialog.close();return true;}
 if(currentRoom){const wasAI=currentRoom.kind==='ai';closeConversation();switchTab(wasAI&&typeof isAIEnabled==='function'&&isAIEnabled()?'ai':'chats',false);return true;}
 if(currentTab==='preferences'){const back=typeof previousMainTab==='string'&&previousMainTab!=='preferences'&&(previousMainTab!=='ai'||(typeof isAIEnabled==='function'&&isAIEnabled()))?previousMainTab:'friends';switchTab(back);history.replaceState({tab:back},'','/');return true;}
 return false;
}
