/* Hoshi simulator: load simulator.css and this script, then call
 * HoshiSimulator.mount(container). The returned object exposes expand(), restore(),
 * open()/close() aliases, and destroy(). No network calls.
 */
(function (global) {
  'use strict';

  function mount(container) {
    if (!container || container.nodeType !== 1) throw new TypeError('A container element is required');
    const lang = ['zh', 'en', 'ja'].includes(new URLSearchParams(location.search).get('lang')) ? new URLSearchParams(location.search).get('lang') : 'zh';
    const t = {
      zh: {label:'Hoshi 本地模拟器', local:'纯本地模拟 · 不调用模型或工具', expand:'全屏', restore:'恢复', sessions:'会话', new:'＋ 新建', saved:'会话仅保存在本页面内。', theme:'主题', transcript:'对话记录，NORMAL 模式', input:'输入消息', placeholder:'按 i 或点击输入；Enter 发送，Shift+Enter 换行', send:'发送', touch:'触摸快捷键', insert:'输入', leader:'Space 菜单', models:'模型', hint:'NORMAL: i 输入 · j/k 浏览 · gg/G 首尾 · Space 菜单 · Esc 返回', you:'你', tool:'工具 · 模拟', simulated:'模拟', command:'SPC · 命令', chooseModel:'选择模拟模型', resume:'恢复模拟会话', closeMenu:'关闭菜单', wait:'请等待当前模拟回复完成。', newSession:'新会话 ', streaming:'正在模拟流式输出…', done:'模拟回复完成。', reply: text => '## 本地模拟回复\n你输入了：' + text + '\n\n这是预设的流式演示，**没有调用模型**。可以继续输入，或按 Space Space 切换模拟模型。', titles:['理解项目','代码笔记'], sample:['帮我了解这个项目的结构。','read  README.md  ·  模拟完成','## 项目概览\n这是一个终端优先的聊天工具。\n\n- 用 `hoshi` 启动\n- 使用 Space 打开命令菜单\n\n```go\nfunc main() {\n    fmt.Println("hello, hoshi")\n}\n```','接下来可以做什么？','grep  TODO  ·  模拟完成','可以先阅读文档，再选择一个小任务。这里的工具输出是预设示例。','解释 append 的行为。','Go 的 `append` 可能复用底层数组，容量不足时则会分配新数组。']},
      en: {label:'Hoshi local simulator', local:'Local simulation · no models or tools are called', expand:'Expand', restore:'Restore', sessions:'Sessions', new:'＋ New', saved:'Sessions are kept on this page only.', theme:'Theme', transcript:'Conversation, NORMAL mode', input:'Message', placeholder:'Press i or click to type; Enter sends, Shift+Enter adds a line', send:'Send', touch:'Touch shortcuts', insert:'Type', leader:'Space menu', models:'Models', hint:'NORMAL: i type · j/k scroll · gg/G top/bottom · Space menu · Esc back', you:'YOU', tool:'TOOL · SIMULATED', simulated:'simulated', command:'SPC · Commands', chooseModel:'Choose a simulated model', resume:'Restore a simulated session', closeMenu:'Close menu', wait:'Please wait for the current simulated reply.', newSession:'New session ', streaming:'Simulating a streaming reply…', done:'Simulated reply complete.', reply: text => '## Local simulated reply\nYou wrote: ' + text + '\n\nThis is a preset streaming demo; **no model was called**. Keep typing or press Space Space to switch simulated models.', titles:['Explore the project','Code notes'], sample:['Help me understand the project structure.','read  README.md  ·  simulated','## Project overview\nThis is a terminal-first chat tool.\n\n- Start with `hoshi`\n- Press Space to open the command menu\n\n```go\nfunc main() {\n    fmt.Println("hello, hoshi")\n}\n```','What can I do next?','grep  TODO  ·  simulated','Read the documentation, then choose a small task. Tool output here is preset.','Explain how append works.','Go `append` may reuse the underlying array, or allocate a new one if capacity is insufficient.']},
      ja: {label:'Hoshi ローカルシミュレーター', local:'ローカルでの模擬動作 · モデルやツールは呼び出しません', expand:'全画面', restore:'元に戻す', sessions:'セッション', new:'＋ 新規', saved:'セッションはこのページ内にのみ保存されます。', theme:'テーマ', transcript:'会話履歴、NORMAL モード', input:'メッセージ入力', placeholder:'i またはクリックで入力、Enter で送信、Shift+Enter で改行', send:'送信', touch:'タッチ操作', insert:'入力', leader:'Space メニュー', models:'モデル', hint:'NORMAL: i 入力 · j/k スクロール · gg/G 先頭/末尾 · Space メニュー · Esc 戻る', you:'あなた', tool:'ツール · 模擬', simulated:'模擬', command:'SPC · コマンド', chooseModel:'模擬モデルを選択', resume:'模擬セッションを復元', closeMenu:'メニューを閉じる', wait:'現在の模擬応答が終わるまでお待ちください。', newSession:'新規セッション ', streaming:'ストリーミング応答を模擬中…', done:'模擬応答が完了しました。', reply: text => '## ローカル模擬応答\n入力内容：' + text + '\n\nこれは定型のストリーミングデモです。**モデルは呼び出していません**。続けて入力するか、Space Space で模擬モデルを切り替えられます。', titles:['プロジェクトを理解する','コードメモ'], sample:['プロジェクトの構成を教えてください。','read  README.md  ·  模擬完了','## プロジェクト概要\nターミナルを中心としたチャットツールです。\n\n- `hoshi` で起動\n- Space でコマンドメニューを開く\n\n```go\nfunc main() {\n    fmt.Println("hello, hoshi")\n}\n```','次に何ができますか？','grep  TODO  ·  模擬完了','ドキュメントを読んで、小さなタスクを選びましょう。ツール出力は定型の例です。','append の動作を説明してください。','Go の `append` は基底配列を再利用する場合と、容量不足で新しく確保する場合があります。']}
    }[lang];
    const root = document.createElement('section');
    root.className = 'hoshi-sim';
    root.setAttribute('aria-label', t.label);
    root.innerHTML = '<div class="hs-window"><header class="hs-header"><strong>✦ HOSHI <small></small></strong><span class="hs-local"></span><button type="button" data-action="expand"></button></header><div class="hs-layout"><aside class="hs-sidebar"><div class="hs-label"><span></span><button type="button" data-action="new"></button></div><div class="hs-sessions"></div><p></p></aside><div class="hs-main"><div class="hs-toolbar"><span class="hs-session-title"></span><div class="hs-theme"><button type="button" data-action="theme" aria-haspopup="menu" aria-expanded="false"></button><div class="hs-theme-menu" role="menu" hidden></div></div></div><div class="hs-transcript" tabindex="0" role="log" aria-live="off"></div><div class="hs-menu" hidden></div><div class="hs-notice" role="status" aria-live="polite"></div><form class="hs-composer"><label>› <span class="hs-sr"></span><textarea rows="2"></textarea></label><button type="submit"></button></form><div class="hs-status"><span class="hs-mode">-- NORMAL --</span><span class="hs-tokens"></span><button type="button" data-action="eco"></button><button type="button" data-action="models"></button></div><div class="hs-touch"><button type="button" data-action="insert"></button><button type="button" data-action="up" aria-label="↑">↑</button><button type="button" data-action="down" aria-label="↓">↓</button><button type="button" data-action="leader"></button><button type="button" data-action="sessions"></button><button type="button" data-action="models"></button></div><div class="hs-hint"></div></div></div></div>';
    container.appendChild(root);
    const q = s => root.querySelector(s);
    const transcript = q('.hs-transcript'), input = q('textarea'), menu = q('.hs-menu');
    q('.hs-header small').textContent = ' / ' + {zh:'模拟器', en:'simulator', ja:'シミュレーター'}[lang];
    q('.hs-local').textContent = t.local; q('.hs-label span').textContent = t.sessions; q('[data-action="new"]').textContent = t.new;
    q('.hs-sessions').setAttribute('aria-label', t.sessions); q('.hs-sidebar p').textContent = t.saved;
    transcript.setAttribute('aria-label', t.transcript); input.setAttribute('aria-label', t.input); input.placeholder = t.placeholder;
    q('.hs-sr').textContent = t.input; q('[type="submit"]').textContent = t.send; q('.hs-touch').setAttribute('aria-label', t.touch);
    q('[data-action="insert"]').textContent = t.insert; q('[data-action="leader"]').textContent = t.leader; q('[data-action="sessions"]').textContent = t.sessions; q('.hs-hint').textContent = t.hint;
    const models = ['qwen-local', 'claude-demo', 'gpt-demo'];
    const sessions = [
      { title: t.titles[0], messages: [...t.sample.slice(0, 6).map((text, i) => ({role: ['user','tool','assistant'][i % 3], text})),
        {role:'user',text:{zh:'请修复测试初始化顺序。',en:'Please fix the test setup order.',ja:'テストの初期化順序を修正してください。'}[lang]},
        {role:'tool',text:{zh:'edit  setup_test.go  ·  模拟修改',en:'edit  setup_test.go  ·  simulated edit',ja:'edit  setup_test.go  ·  模擬編集'}[lang]},
        {role:'assistant',text:{zh:'已先创建目录，再加载测试数据：',en:'Created the directory before loading the fixture:',ja:'フィクスチャの読み込み前にディレクトリを作成しました：'}[lang]+'\n\n```diff\n+ os.MkdirAll(dir, 0755)\n  loadFixture(dir)\n```'}] },
      { title: t.titles[1], messages: t.sample.slice(6).map((text, i) => ({role: i ? 'assistant' : 'user', text})) }
    ];
    let current = 0, mode = 'NORMAL', model = 0, eco = false, menuKind = '', previousFocus = null, timer = null, pendingG = false, destroyed = false;
    let draft = '';
    function el(tag, text, cls) { const node = document.createElement(tag); if (text != null) node.textContent = text; if (cls) node.className = cls; return node; }
    // A deliberately small Markdown subset: build DOM nodes, never interpret HTML.
    function inline(parent, text) {
      const re = /(`[^`]+`|\*\*[^*]+\*\*|\[[^\]]+\]\([^)]+\))/g; let last = 0, match;
      while ((match = re.exec(text))) {
        parent.appendChild(document.createTextNode(text.slice(last, match.index)));
        const token = match[0];
        if (token[0] === '`') parent.appendChild(el('code', token.slice(1, -1)));
        else if (token.startsWith('**')) parent.appendChild(el('strong', token.slice(2, -2)));
        else {
          const parts = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(token); let url;
          try { url = new URL(parts[2], location.href); } catch (_) { url = null; }
          if (url && (url.protocol === 'http:' || url.protocol === 'https:')) { const a = el('a', parts[1]); a.href = url.href; a.target = '_blank'; a.rel = 'noopener noreferrer'; parent.appendChild(a); }
          else parent.appendChild(document.createTextNode(parts[1]));
        }
        last = re.lastIndex;
      }
      parent.appendChild(document.createTextNode(text.slice(last)));
    }
    function markdown(node, text) {
      const lines = text.split('\n'); let code = null, list = null;
      lines.forEach(line => {
        if (line.startsWith('```')) { if (code) { code = null; } else { const pre = el('pre'); code = el('code'); pre.appendChild(code); node.appendChild(pre); } list = null; return; }
        if (code) { code.textContent += (code.textContent ? '\n' : '') + line; return; }
        if (!line.trim()) { list = null; return; }
        const heading = /^(#{1,3})\s+(.+)$/.exec(line), item = /^[-*]\s+(.+)$/.exec(line);
        if (item) { if (!list) { list = el('ul'); node.appendChild(list); } const li = el('li'); inline(li, item[1]); list.appendChild(li); return; }
        list = null; const block = el(heading ? 'h' + (heading[1].length + 2) : 'p'); inline(block, heading ? heading[2] : line); node.appendChild(block);
      });
    }
    function setMode(next, focus = true) { mode = next; root.dataset.mode = next; q('.hs-mode').textContent = '-- ' + next + ' --'; if (focus) (next === 'INSERT' ? input : transcript).focus(); }
    function render() {
      const session = sessions[current]; q('.hs-session-title').textContent = session.title;
      const list = q('.hs-sessions'); list.replaceChildren();
      sessions.forEach((s, i) => { const b = el('button', s.title); b.type = 'button'; b.setAttribute('aria-current', i === current ? 'true' : 'false'); b.addEventListener('click', () => selectSession(i)); list.appendChild(b); });
      transcript.replaceChildren();
      session.messages.forEach(msg => { const article = el('article', null, 'hs-message hs-' + msg.role); const label = el('div', msg.role === 'user' ? '› ' + t.you : msg.role === 'tool' ? '◆ ' + t.tool : '✦ HOSHI · ' + t.simulated, 'hs-message-label'); article.appendChild(label); const content = el('div'); if (msg.role === 'assistant') markdown(content, msg.text); else content.textContent = msg.text; article.appendChild(content); transcript.appendChild(article); });
      q('.hs-tokens').textContent = 'TOK ~' + Math.ceil(session.messages.reduce((n, m) => n + m.text.length, 0) / 4) + ' · ' + t.simulated;
      q('[data-action="eco"]').textContent = 'ECO ' + (eco ? 'ON' : 'OFF');
      root.querySelectorAll('[data-action="models"]').forEach(b => b.textContent = t.models + ' ' + models[model]);
    }
    function selectSession(i) { if (timer) { q('.hs-notice').textContent = t.wait; return; } draft = input.value; current = i; input.value = ''; draft = ''; hideMenu(); render(); transcript.scrollTop = transcript.scrollHeight; setMode('NORMAL'); }
    function hideMenu() { menu.hidden = true; menu.replaceChildren(); menuKind = ''; }
    function showMenu(kind) {
      closeTheme(); menuKind = kind; menu.hidden = false; menu.replaceChildren();
      const title = el('strong', kind === 'leader' ? t.command : kind === 'models' ? t.chooseModel : t.resume); menu.appendChild(title);
      const items = kind === 'leader' ? [['Space / m', t.models, () => showMenu('models')], ['r', t.resume, () => showMenu('sessions')], ['n', t.new, newSession], ['Esc', t.closeMenu, hideMenu]] : kind === 'models' ? models.map((m, i) => [String(i + 1), m + (i === model ? ' ✓' : ''), () => { model = i; hideMenu(); render(); setMode('NORMAL'); }]) : sessions.map((s, i) => [String(i + 1), s.title, () => selectSession(i)]);
      if (kind === 'sessions') items.push(['n', t.new, newSession]);
      items.forEach(([key, label, fn]) => { const button = el('button', key + '  ' + label); button.type = 'button'; button.addEventListener('click', fn); menu.appendChild(button); });
    }
    function newSession() { if (timer) { q('.hs-notice').textContent = t.wait; return; } sessions.push({ title: t.newSession + (sessions.length + 1), messages: [] }); selectSession(sessions.length - 1); }
    function send() {
      const text = input.value.trim(); if (!text || timer) return;
      const session = sessions[current]; session.messages.push({ role: 'user', text }); input.value = ''; draft = ''; setMode('NORMAL');
      const reply = { role: 'assistant', text: '' }; session.messages.push(reply);
      const response = t.reply(text);
      let pos = 0; q('.hs-notice').textContent = t.streaming; render();
      timer = setInterval(() => { pos = Math.min(response.length, pos + 3); reply.text = response.slice(0, pos); render(); transcript.scrollTop = transcript.scrollHeight; if (pos >= response.length) { clearInterval(timer); timer = null; q('.hs-notice').textContent = t.done; } }, 35);
    }
    function action(name) {
      if (name === 'expand') { if (expanded) restore(); else expand(); } else if (name === 'theme') toggleTheme(); else if (name === 'insert') { hideMenu(); setMode('INSERT'); } else if (name === 'up') transcript.scrollTop -= 70; else if (name === 'down') transcript.scrollTop += 70; else if (name === 'leader') { setMode('NORMAL'); showMenu('leader'); } else if (name === 'models' || name === 'sessions') { setMode('NORMAL'); showMenu(name); } else if (name === 'new') newSession(); else if (name === 'eco') { eco = !eco; render(); }
    }
    root.addEventListener('click', e => { const button = e.target.closest('[data-action]'); if (button && root.contains(button)) action(button.dataset.action); });
    const themeButton = q('[data-action="theme"]'), themeMenu = q('.hs-theme-menu');
    function updateTheme() { themeButton.textContent = t.theme + ': ' + root.dataset.theme + ' ▾'; }
    function closeTheme() { themeMenu.hidden = true; themeButton.setAttribute('aria-expanded', 'false'); }
    function toggleTheme() { if (!themeMenu.hidden) { closeTheme(); return; } hideMenu(); themeMenu.hidden = false; themeButton.setAttribute('aria-expanded', 'true'); themeMenu.querySelector('[aria-checked="true"]').focus(); }
    ['default', 'blue', 'kanagawa'].forEach(value => { const b = el('button', value); b.type = 'button'; b.setAttribute('role', 'menuitemradio'); b.addEventListener('click', () => { root.dataset.theme = value; updateTheme(); themeMenu.querySelectorAll('button').forEach(item => item.setAttribute('aria-checked', String(item === b))); closeTheme(); themeButton.focus(); }); b.setAttribute('aria-checked', String(value === 'default')); themeMenu.appendChild(b); });
    root.addEventListener('click', e => { if (!e.target.closest('.hs-theme')) closeTheme(); });
    document.addEventListener('click', outsideClick);
    function outsideClick(e) { if (!root.contains(e.target)) closeTheme(); }
    updateTheme();
    input.addEventListener('focus', () => setMode('INSERT', false));
    q('form').addEventListener('submit', e => { e.preventDefault(); send(); });
    root.addEventListener('keydown', e => {
      if (e.isComposing) return;
      if (!themeMenu.hidden && (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Home' || e.key === 'End')) { const items = Array.from(themeMenu.querySelectorAll('button')); const i = items.indexOf(document.activeElement); const next = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : (i + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length; items[next].focus(); e.preventDefault(); return; }
      if (e.key === 'Tab' && !themeMenu.hidden) closeTheme();
      if (e.key === 'Tab' && expanded) { const visible = Array.from(root.querySelectorAll('button, textarea, [tabindex="0"]')).filter(x => !x.closest('[hidden]') && x.getClientRects().length); if (visible.length) { const i = visible.indexOf(document.activeElement); if (e.shiftKey && i === 0) { e.preventDefault(); visible[visible.length - 1].focus(); } else if (!e.shiftKey && i === visible.length - 1) { e.preventDefault(); visible[0].focus(); } } return; }
      if (e.key === 'Escape') { e.preventDefault(); if (!themeMenu.hidden) { closeTheme(); themeButton.focus(); } else if (menuKind) { hideMenu(); setMode('NORMAL'); } else if (mode === 'INSERT') { draft = input.value; setMode('NORMAL'); } else if (expanded) restore(); return; }
      if (mode === 'INSERT' && e.target === input) { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); send(); } return; }
      if (e.target.matches('button') && e.key !== ' ') return;
      if (menuKind) { if (menuKind === 'leader') { if (e.key === ' ' || e.key === 'm') showMenu('models'); else if (e.key === 'r') showMenu('sessions'); else if (e.key === 'n') newSession(); else return; } else if (/^[1-9]$/.test(e.key)) { const b = menu.querySelectorAll('button')[Number(e.key) - 1]; if (b) b.click(); } else if (e.key === 'Backspace') showMenu('leader'); else return; e.preventDefault(); return; }
      if (e.target !== transcript) return;
      if (e.key === 'i' || e.key === 'Enter') { input.value = draft || input.value; setMode('INSERT'); } else if (e.key === ' ') showMenu('leader'); else if (e.key === 'j' || e.key === 'ArrowDown') transcript.scrollTop += 48; else if (e.key === 'k' || e.key === 'ArrowUp') transcript.scrollTop -= 48; else if (e.key === 'G') transcript.scrollTop = transcript.scrollHeight; else if (e.key === 'g') { if (pendingG) transcript.scrollTop = 0; pendingG = !pendingG; e.preventDefault(); return; } else return;
      pendingG = false; e.preventDefault();
    });
    let expanded = false;
    function expand() { if (destroyed || expanded) return; previousFocus = document.activeElement; expanded = true; root.classList.add('hs-expanded'); root.setAttribute('role', 'dialog'); root.setAttribute('aria-modal', 'true'); q('[data-action="expand"]').textContent = t.restore; setMode('NORMAL'); }
    function restore() { if (!expanded) return; expanded = false; closeTheme(); hideMenu(); root.classList.remove('hs-expanded'); root.removeAttribute('role'); root.removeAttribute('aria-modal'); q('[data-action="expand"]').textContent = t.expand; if (previousFocus && previousFocus.isConnected) previousFocus.focus(); }
    function destroy() { if (destroyed) return; restore(); clearInterval(timer); document.removeEventListener('click', outsideClick); root.remove(); destroyed = true; }
    root.dataset.theme = 'default'; q('[data-action="expand"]').textContent = t.expand; render(); setMode('NORMAL', false);
    return { expand, restore, open: expand, close: restore, destroy };

  }
  global.HoshiSimulator = { mount };
})(window);
