package webchat

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWebSettingsLanguagesAndThemesBrowser(t *testing.T) {
	var modelChanged atomic.Bool
	script := `(async()=>{
 const assert=(ok,label)=>{if(!ok)throw Error(label)};
 const name=id=>$(id).getAttribute('aria-label');
 const background=el=>getComputedStyle(el).backgroundColor;
 const theme=()=>document.documentElement.dataset.theme;
 const choose=(id,value)=>{
   $(id+'Button').click();
   const menu=$(id+'Options');
   const rect=menu.getBoundingClientRect();
   assert(menu.matches(':popover-open')&&rect.left>=0&&rect.right<=innerWidth&&rect.top>=0&&rect.bottom<=innerHeight,id+' custom menu fits');
   const option=[...menu.querySelectorAll('[role=option]')][value];
   const r=option.getBoundingClientRect();
   assert(option.contains(document.elementFromPoint(r.left+r.width/2,r.top+r.height/2)),id+' option is clickable');
   option.click();
   assert(!menu.matches(':popover-open')&&document.activeElement===$(id+'Button'),id+' dismisses and returns focus');
 };
 await browserWait(()=>conversations.some(s=>s.id==='local')&&!$('modelSelectButton').disabled,'settings and conversations loaded');
 await openSession('local');
 if(sessionStorage.getItem('settings-reload')){
   assert(theme()==='dark'&&document.documentElement.lang==='ja','theme and language survive page reload');
   return;
 }
 assert(theme()==='dark'&&document.documentElement.lang==='en','invalid preferences use valid defaults');
 const model=$('modelSelectButton');
 const key=(el,key)=>el.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}));
 model.focus();key(model,'ArrowDown');
 assert($('modelSelectOptions').matches(':popover-open'),'keyboard opens custom model menu');
 key(document.activeElement,'End');
 assert(document.activeElement.textContent==='two','keyboard moves to last option');
 key(document.activeElement,'Escape');
 assert(document.activeElement===model&&!$('modelSelectOptions').matches(':popover-open'),'Escape dismisses custom model menu');
 choose('modelSelect',1);
 await browserWait(()=>$('modelSelectButton').textContent.trim()==='two','model action is persisted by API');
 await addFiles([new File(['text'],'file.txt')]);
 $('toggle').click();$('sidebarSettings').click();
 const pop=$('settingsPop'), workspace=document.querySelector('.workspace');
 const popRect=pop.getBoundingClientRect();
 assert(Math.abs(popRect.left+popRect.width/2-innerWidth/2)<1&&Math.abs(popRect.top+popRect.height/2-innerHeight/2)<1,'settings dialog is centered');
 document.querySelector('[data-settings-tab="model"]').click();
 choose('settingsThinking',1);
 assert($('settingsThinkingButton').textContent==='On','thinking mode selection');
 choose('settingsThinking',0);
 document.querySelector('[data-settings-tab="general"]').click();
 const backgrounds=()=>[workspace,pop,document.querySelector('.assistant pre')].map(background);
 for(const [index,language,refresh,settings,toggle,remove,light,dark,voiceClose] of [
   [0,'zh-CN','刷新会话','设置','切换侧栏','移除附件','浅色','深色','关闭'],
   [1,'en','Refresh sessions','Settings','Toggle sidebar','Remove attachment','Light','Dark','Close'],
   [2,'ja','会話を更新','設定','サイドバーを切り替える','添付ファイルを削除','ライト','ダーク','閉じる']
 ]){
   choose('settingsLanguage',index);
   assert(document.documentElement.lang===language&&!pop.hidden,'settings language '+language);
   assert(name('sidebarRefresh')===refresh&&$('railRefresh').title===refresh&&name('sidebarSettings')===settings&&name('toggle')===toggle&&name('voiceClose')===voiceClose,'localized control names '+language);
   assert(name('search')===$('search').placeholder&&$('files').querySelector('button').getAttribute('aria-label')===remove+': file.txt','existing attachment and search labels '+language);
   choose('settingsTheme',0);
   assert(theme()==='light'&&getComputedStyle(document.documentElement).colorScheme==='light'&&$('settingsThemeButton').textContent===light,'light theme '+language);
   const lightColors=backgrounds();
   choose('settingsTheme',1);
   assert(theme()==='dark'&&getComputedStyle(document.documentElement).colorScheme==='dark'&&$('settingsThemeButton').textContent===dark,'dark theme '+language);
   assert(backgrounds().every((color,i)=>color!==lightColors[i]),'theme colors for workspace, settings and code '+language);
 }
 const checkbox=$('settingsHideUntitled');checkbox.click();
 assert(checkbox.checked&&$('hideUntitled').checked&&getComputedStyle(checkbox).appearance==='none','custom checkbox keeps semantic state');
 $('settingsClose').click();
 const rename=askDialog('Dialog','');const dialog=document.querySelector('.dialog-box');
 assert(background(dialog)===background(pop),'dialog uses the dark surface');
 dialog.querySelector('.attach').click();await rename;
 sessionStorage.setItem('settings-reload','1');location.reload();
 await new Promise(()=>{});
 })()`
	handler := webChatBrowserPage(script, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/settings":
			_, _ = io.WriteString(w, `{"language":"en"}`)
		case "/api/sessions":
			_, _ = io.WriteString(w, `[{"id":"local","name":"Example"}]`)
		case "/api/sessions/local":
			model := "one"
			if modelChanged.Load() {
				model = "two"
			}
			_, _ = io.WriteString(w, `{"id":"local","model":"`+model+`","turns":[{"user":"hello","assistant_html":"<pre><code>code</code></pre>"}]}`)
		case "/api/sessions/local/model":
			modelChanged.Store(true)
			_, _ = io.WriteString(w, `{}`)
		case "/api/models":
			_, _ = io.WriteString(w, `{"installed":["one","two"],"current":"one"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	runBrowserPage(t, "/page", 390, 844, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			handler.ServeHTTP(w, r)
			return
		}
		seed := `<script>if(!sessionStorage.getItem('settings-reload')){localStorage.setItem('hoshi-web-theme','invalid');localStorage.setItem('hoshi-web-language','constructor')}</script>`
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		html := strings.Replace(page, "<head>", "<head>"+seed, 1)
		_, _ = io.WriteString(w, strings.Replace(html, "</body>", browserScript(script)+"</body>", 1))
	}))
}
