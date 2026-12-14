package webchat

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposerBrowser(t *testing.T) {
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("Chrome unavailable")
	}
	script := `<script>(async()=>{try{
 const t=document.querySelector('#message'), b=document.querySelector('#composerExpand');
 const expected=new URLSearchParams(location.search);
 if(innerWidth!==Number(expected.get('width'))||innerHeight!==Number(expected.get('height')))throw Error('viewport '+innerWidth+'x'+innerHeight);
 t.value=Array(80).fill('long draft').join('\n');t.dispatchEvent(new Event('input'));t.focus();t.setSelectionRange(2,12);
 if(t.scrollHeight<=t.clientHeight || getComputedStyle(t).scrollbarColor.startsWith('rgba(0, 0, 0, 0)'))throw Error('scrollbar');
 b.click();if(b.getAttribute('aria-expanded')!=='true'||document.activeElement!==t||t.selectionStart!==2||t.selectionEnd!==12)throw Error('expand selection');
 t.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',isComposing:true,bubbles:true,cancelable:true}));
 if(b.getAttribute('aria-expanded')!=='true')throw Error('composition escape collapsed editor');
 const dt=new DataTransfer();for(let i=0;i<30;i++)dt.items.add(new File(['x'],'draft-'+i+'.txt',{type:'text/plain'}));document.querySelector('#upload').files=dt.files;document.querySelector('#upload').dispatchEvent(new Event('change'));
 t.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}));
 const files=document.querySelector('#files'),actions=document.querySelector('.actions');
 if(b.getAttribute('aria-expanded')!=='false'||!files.textContent.includes('draft-0.txt')||t.value.split('\n').length!==80)throw Error('collapse draft');
 const fr=files.getBoundingClientRect(),br=b.getBoundingClientRect(),ar=actions.getBoundingClientRect();
 if(br.top<fr.bottom)throw Error('expand button overlaps attachments');
 if(innerWidth<=700&&(files.scrollHeight<=files.clientHeight||ar.top<0||ar.bottom>innerHeight))throw Error('mobile attachment layout');
 const remove=files.querySelector('.chip-remove'),rr=remove.getBoundingClientRect();
 if(document.elementFromPoint(rr.left+rr.width/2,rr.top+rr.height/2)!==remove)throw Error('attachment button covered');
 remove.click();if(files.textContent.includes('draft-0.txt'))throw Error('remove attachment');
 if(innerWidth<=700){files.scrollTop=files.scrollHeight;if(files.scrollTop<=0)throw Error('attachment scroll')}
 current='test';openSession=async()=>{};window.fetch=async()=>new Response('event: stopped-before-token\ndata: {}\n\n');
 t.value='  '+t.value+'  ';t.dispatchEvent(new Event('input'));const draft=t.value;
 await document.querySelector('#composer').onsubmit({preventDefault(){}});
 if(t.value!==draft||!files.textContent.includes('draft-1.txt')||t.scrollHeight<=t.clientHeight)throw Error('cancel restore');
 parent.document.body.dataset.composerTest='passed';
 }catch(e){parent.document.body.dataset.composerTest='failed: '+e.message}})();</script>`
	html := strings.Replace(page, "</body>", script+"</body>", 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			width, height := r.URL.Query().Get("width"), r.URL.Query().Get("height")
			fmt.Fprintf(w, `<iframe style="border:0;width:%spx;height:%spx" src="/page?width=%s&amp;height=%s"></iframe>`, width, height, width, height)
			return
		}
		if r.URL.Path == "/page" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(html))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/sessions" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	for _, size := range []struct{ width, height int }{{1280, 800}, {390, 844}} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			url := fmt.Sprintf("%s/?width=%d&height=%d", server.URL, size.width, size.height)
			cmd := exec.Command(chrome, "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage", "--user-data-dir="+filepath.Join(t.TempDir(), "profile"), "--window-size=1400,1000", "--virtual-time-budget=3000", "--dump-dom", url)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("chrome: %v %s", err, stderr.String())
			}
			if !bytes.Contains(out, []byte(`data-composer-test="passed"`)) {
				t.Fatalf("composer browser test failed: %s", out)
			}
		})
	}
}
