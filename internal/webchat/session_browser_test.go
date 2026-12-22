package webchat

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLivePiAndWorkspaceIndexBrowser(t *testing.T) {
	var indexCalls, transcriptCalls atomic.Int32
	var workspaceAdded atomic.Bool
	script := `(async()=>{
 const assert=(ok,label)=>{if(!ok)throw Error(label)};
 const listed=label=>$('list').textContent.includes(label);
 const assistant=()=>$('messageList').querySelector('.assistant')?.textContent;
 const counts=()=>api('/fixture/counts');
 await browserWait(()=>listed('Local'),'initial index ready and local session listed');
 assert(document.body.classList.contains('home-mode')&&current==='','starts on home screen');
 await openSession('local');
 assert(current==='local','opened local session');
 assert((await counts()).cached===1,'scan should be followed by a cache-only request');
 const message=$('message'), upload=$('upload');
 message.value='draft to keep';message.setSelectionRange(2,6);
 const files=new DataTransfer();
 const jpeg=await new Promise(resolve=>document.createElement('canvas').toBlob(resolve,'image/jpeg'));
 for(const file of [
   new File(['KEY=value\n'],'Makefile'),
   new File(['hello'],'custom.unknown',{type:'application/octet-stream'}),
   new File([jpeg],'PICTURE.JPG'),
   new File(['GIF89a'],'mislabeled.png',{type:'image/png'}),
   new File([Uint8Array.of(0xff,0x00)],'bad.txt',{type:'text/plain'}),
   new File([Uint8Array.of(0x47,0x49,0x46,0,0xff)],'bad.gif',{type:'image/gif'})
 ])files.items.add(file);
 upload.files=files.files;upload.dispatchEvent(new Event('change'));await fileQueue;
 assert(!upload.accept&&queuedFiles.map(f=>f.name).join(',')==='Makefile,custom.unknown,PICTURE.JPG','attachment validation');
 await browserWait(()=>$('files').querySelector('img')?.naturalWidth>0,'preview loads for JPEG with empty MIME');
 const normalFetch=window.fetch.bind(window);
 const hold=url=>{
   let release, seen=false;
   const gate=new Promise(resolve=>release=resolve);
   window.fetch=(path,options)=>{if(path===url){seen=true;return gate.then(()=>normalFetch(path,options))}return normalFetch(path,options)};
   return {release,seen:()=>seen};
 };
 const models=hold('/api/models');
 const modelLoad=loadModels();
 await openSession('pi-external');
 assert(assistant()==='external reply 1'&&message.readOnly&&$('send').disabled&&$('attach').disabled&&$('modelSelectButton').disabled&&$('settingsModelButton').disabled,'Pi read-only before models resolve');
 assert(getComputedStyle($('modelSelectButton')).appearance==='none'&&getComputedStyle($('piSessions')).appearance==='none','drawn controls');
 models.release();await modelLoad;
 assert($('modelSelectButton').disabled&&$('settingsModelButton').disabled,'late model load must respect Pi read-only');
 await browserWait(()=>assistant()==='external reply 2','Pi transcript timer');
 assert(message.value==='draft to keep'&&message.selectionStart===2&&message.selectionEnd===6&&queuedFiles.length===3,'live refresh keeps draft, selection and attachments');
 assert((await counts()).index===2,'Pi transcript polling must not refresh workspace index');
 const pendingTranscript=hold('/api/sessions/pi-external');
 const loadingTranscript=refreshTranscript();
 assert(pendingTranscript.seen(),'transcript request in flight');
 await openSession('local');
 pendingTranscript.release();await loadingTranscript;
 assert(current==='local'&&assistant()==='local reply'&&!message.readOnly&&!$('modelSelectButton').disabled,'late Pi refresh must not replace local session');
 const pendingPi=hold('/api/sessions/pi-external');
 const openingPi=openSession('pi-external');
 await openSession('local');
 pendingPi.release();await openingPi;
 assert(current==='local'&&!$('send').disabled,'late Pi open must not change local controls');
 const pendingCreate=hold('/api/sessions');
 const creating=create();
 await openSession('pi-external');
 window.fetch=normalFetch;pendingCreate.release();await creating;
 assert(current==='pi-external'&&$('send').disabled,'late new session must not take over navigation');
 await browserWait(()=>listed('Created during test'),'ready index restarts after create');
 await api('/fixture/add-workspace',{method:'POST'});
 await browserWait(()=>listed('Cross-workspace chat'),'index refresh after ready');
 const beforeBackground=await counts();
 Object.defineProperty(document,'hidden',{configurable:true,value:true});
 document.dispatchEvent(new Event('visibilitychange'));
 await new Promise(resolve=>setTimeout(resolve,2300));
 const hidden=await counts();
 assert(hidden.index===beforeBackground.index&&hidden.transcript===beforeBackground.transcript,'background should not poll');
 Object.defineProperty(document,'hidden',{configurable:true,value:false});
 document.dispatchEvent(new Event('visibilitychange'));
 await browserWait(()=>assistant()===('external reply '+(hidden.transcript+1)),'visibility Pi refresh');
 assert((await counts()).index===hidden.index+1,'visibility refreshes list');
 })()`
	var cached, created atomic.Int32
	runBrowserPage(t, "/page", 390, 844, webChatBrowserPage(script, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/settings":
			_, _ = io.WriteString(w, `{"pi_sessions":true}`)
		case "/api/models":
			_, _ = io.WriteString(w, `{"installed":["one","two"],"current":"one"}`)
		case "/api/sessions":
			if r.Method == http.MethodPost {
				created.Add(1)
				_, _ = io.WriteString(w, `{"id":"created"}`)
				return
			}
			if r.URL.Query().Get("refresh") == "0" {
				cached.Add(1)
			}
			if indexCalls.Add(1) == 1 {
				w.Header().Set("X-Hoshi-Index-Status", "scanning")
				_, _ = io.WriteString(w, `[]`)
				return
			}
			var rows = []string{`{"id":"local","name":"Local"}`, `{"id":"pi-external","name":"External Pi","source":"pi"}`}
			if created.Load() != 0 {
				rows = append(rows, `{"id":"created","name":"Created during test"}`)
			}
			if workspaceAdded.Load() {
				rows = append(rows, `{"id":"other","name":"Cross-workspace chat","workspace":"/another/project"}`)
			}
			_, _ = fmt.Fprintf(w, `[%s]`, strings.Join(rows, ","))
		case "/api/sessions/local":
			_, _ = io.WriteString(w, `{"id":"local","name":"Local","turns":[{"user":"local question","assistant":"local reply"}]}`)
		case "/api/sessions/pi-external":
			_, _ = fmt.Fprintf(w, `{"id":"pi-external","name":"External Pi","source":"pi","turns":[{"user":"external question","assistant":"external reply %d"}]}`, transcriptCalls.Add(1))
		case "/fixture/counts":
			_, _ = fmt.Fprintf(w, `{"index":%d,"cached":%d,"transcript":%d}`, indexCalls.Load(), cached.Load(), transcriptCalls.Load())
		case "/fixture/add-workspace":
			workspaceAdded.Store(true)
			_, _ = io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	})))
}
