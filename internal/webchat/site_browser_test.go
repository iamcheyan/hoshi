package webchat

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSiteLanguagesAndSimulatorBrowser(t *testing.T) {
	root := filepath.Join("..", "..", "site")
	index, err := os.ReadFile(filepath.Join(root, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	script := `(async()=>{
 const assert=(ok,label)=>{if(!ok)throw Error(label)};
 const q=selector=>document.querySelector(selector);
 const requested=new URLSearchParams(location.search).get('lang');
 const lang=['en','ja'].includes(requested)?requested:'zh', expectedLang=lang==='zh'?'zh-CN':lang;
 const themeLabel={zh:'切换颜色主题',en:'Toggle color theme',ja:'カラーテーマを切り替える'}[lang];
 function checkTheme(doc){
   const root=doc.documentElement,button=doc.querySelector('#theme');
   assert(button.getAttribute('aria-label')===themeLabel,'localized theme name');
   assert(['light','dark'].includes(root.dataset.theme),'invalid saved theme fallback');
   const win=doc.defaultView;
   doc.body.style.transition='none';
   const previous=win.getComputedStyle(doc.body).backgroundColor;
   button.click();
   assert(win.getComputedStyle(doc.body).backgroundColor!==previous,'theme changes computed background');
   assert(button.getAttribute('aria-pressed')===String(root.dataset.theme==='dark'),'theme pressed state');
 }
 const copy={zh:['终端速度','模拟器','本地模拟回复'],en:['your terminal','simulator','Local simulated reply'],ja:['速さ','シミュレーター','ローカル模擬応答']}[lang];
 assert(document.documentElement.lang===expectedLang&&q('h1').textContent.includes(copy[0]),'localized landing page');
 assert(q('.language a[aria-current="page"]').search==='?lang='+lang,'current language link');
 checkTheme(document);
 location.hash='vim';
 await browserWait(()=>[...document.querySelectorAll('.language a')].every(a=>a.hash==='#vim'),'landing language links keep anchor');
 q('#eco-toggle').click();assert(q('#context-result').classList.contains('active'),'ECO illustration');
 assert(q('.hs-header small').textContent.includes(copy[1]),'localized simulator');
 assert(document.documentElement.scrollWidth<=innerWidth,'landing page overflows');
 const click=selector=>{
   const el=q(selector);el.scrollIntoView({behavior:'instant',block:'center'});
   const r=el.getBoundingClientRect();
   const hit=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);
   assert(el.contains(hit),'control is obscured: '+selector);el.click();
 };
 const sim=q('.hoshi-sim'), transcript=q('.hs-transcript'), input=q('.hs-composer textarea');
 click('[data-action="expand"]');
 assert(sim.classList.contains('hs-expanded')&&sim.getBoundingClientRect().width===innerWidth,'fullscreen fits viewport');
 const key=(target,name,options={})=>target.dispatchEvent(new KeyboardEvent('keydown',{key:name,bubbles:true,cancelable:true,...options}));
 if(innerWidth<=700){
   click('.hs-touch [data-action="sessions"]');
   click('.hs-menu button:nth-of-type(2)');
   click('.hs-touch [data-action="insert"]');
 }else{
   key(transcript,' ');key(transcript,'r');key(transcript,'2');key(transcript,'i');
 }
 assert(q('.hs-session-title').textContent===q('.hs-sessions button:nth-child(2)').textContent,'session switch');
 assert(document.activeElement===input,'insert focuses composer');
 input.value='browser simulation';
 key(input,'Escape',{isComposing:true});
 assert(document.activeElement===input&&sim.dataset.mode==='INSERT','IME Escape preserves insert mode');
 key(input,'Enter');
 await browserWait(()=>transcript.textContent.includes(copy[2])&&transcript.textContent.includes('browser simulation'),'localized streamed reply echoes sent content');
 click('.hs-toolbar [data-action="theme"]');click('.hs-theme-menu button:nth-child(2)');
 assert(sim.dataset.theme==='blue','simulator theme selection');
 click('.hs-status [data-action="models"]');click('.hs-menu button:nth-of-type(2)');
 assert(q('.hs-status [data-action="models"]').textContent.includes('claude-demo'),'simulator model selection');
 key(transcript,'Escape');
 assert(!sim.classList.contains('hs-expanded'),'Escape restores inline simulator');
 for(const path of ['docs.html','vim.html','features.html']){
   const link=q('a[href^="'+path+'"]');
   const target=new URL(link?.href||path+'?lang='+lang,location.href);
   assert(target.searchParams.get('lang')===(link&&lang==='zh'?null:lang),'language carried to '+path);
   if(requested==='invalid')target.searchParams.set('lang','invalid');
   localStorage.setItem('hoshi-theme','invalid');
   const frame=document.createElement('iframe');
   frame.style.cssText='position:absolute;left:-10000px;width:'+innerWidth+'px';
   const loaded=new Promise(resolve=>frame.onload=resolve);
   frame.src=target;document.body.append(frame);await loaded;
   const doc=frame.contentDocument;
   assert(doc.documentElement.lang===expectedLang&&doc.querySelector('h1')?.textContent.trim(),'localized '+path);
   assert(doc.querySelector('.language a[aria-current="page"]').search==='?lang='+lang,'current language in '+path);
   checkTheme(doc);
   assert(doc.documentElement.scrollWidth<=innerWidth,path+' overflows at '+innerWidth+'px');
   frame.remove();
 }
 })()`
	files := http.FileServer(http.Dir(root))
	html := strings.Replace(string(index), "</head>", `<script>localStorage.setItem('hoshi-theme','invalid')</script></head>`, 1)
	html = strings.Replace(html, "</body>", browserScript(script)+"</body>", 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, html)
			return
		}
		files.ServeHTTP(w, r)
	})
	for _, lang := range []string{"zh", "en", "ja", "invalid"} {
		t.Run(lang, func(t *testing.T) { runBrowserPage(t, "/?lang="+lang, 320, 640, handler) })
	}
	t.Run("desktop", func(t *testing.T) { runBrowserPage(t, "/?lang=en", 1280, 800, handler) })
}
