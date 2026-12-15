// The interactive #demo is owned separately; localization here only touches the surrounding page.
(() => {
  const requested = new URLSearchParams(location.search).get('lang');
  const lang = ['zh', 'en', 'ja'].includes(requested) ? requested : 'zh';
  document.documentElement.lang = lang === 'zh' ? 'zh-CN' : lang;
  const links = document.querySelectorAll('.language a');
  document.querySelector(`.language a[href="?lang=${lang}"]`).setAttribute('aria-current', 'page');
  const updateLanguageLinks = () => links.forEach(link => { link.hash = location.hash; });
  updateLanguageLinks();
  window.addEventListener('hashchange', updateLanguageLinks);
  const copy = {
    zh: {
      description: '轻量、键盘优先的终端 AI 助手，支持本地与云端模型。',
      labels: ['01 / 终端 AI 助手', '02 / 理念', '03 / VIM 原生', '04 / ECO 引擎', '05 / 统一界面', '06 / 专注工作流', '07 / 开始使用'],
      headings: ['让 AI 跟上<br>你的<em>终端速度</em>。', '以 Vim 思考。<br><em>用 Hoshi 对话。</em>', '小模型。<br><em>更智能的上下文。</em>', '留在终端。<br><em>保持心流。</em>'],
      cards: ['一个二进制文件。<br>无需运行时。', '阅读。<br>搜索。编辑。执行。', '让对话<br>自由分支。', '无需等待，<br>继续排队。', '每个 token<br>尽在眼前。', '终端优先。<br>支持 Web。'],
      vim: ['› 为什么这个测试失败了？', '临时目录准备就绪之前，测试夹具就已加载。', '› 应该怎么修复？', '初始化时应先创建目录。'],
      stack: ['系统指令', '对话历史', '相关代码', '工具结果', '当前问题'], result: ['相关代码', '当前问题', '最近的决定'], context: '上下文', note: '减少开销 · 留出空间', local: '本地', cloud: '云端', footer: 'hoshi · 开源，终端原生', enable: '启用 ECO', enabled: 'ECO 已启用'
    },
    en: {
      description: 'A lightweight, keyboard-first terminal AI agent for local and cloud models.',
      labels: ['01 / TERMINAL AI AGENT', '02 / THE IDEA', '03 / VIM-NATIVE', '04 / ECO ENGINE', '05 / ONE INTERFACE', '06 / BUILT FOR FLOW', '07 / START HERE'],
      headings: ['AI at the<br><em>speed</em> of your terminal.', 'Think in Vim.<br><em>Chat in Hoshi.</em>', 'Small models.<br><em>Smarter context.</em>', 'Stay in your terminal.<br><em>Stay in flow.</em>'],
      cards: ['One binary.<br>No runtime.', 'Read.<br>Search. Edit. Execute.', 'Conversations<br>that branch.', 'Queue<br>without waiting.', 'Every token<br>in view.', 'Terminal-first.<br>Web-ready.'],
      vim: ['› Why did this test fail?', 'The fixture loads before the temporary directory is ready.', '› How should we fix it?', 'The setup should create the directory first.'],
      stack: ['System instructions', 'Conversation history', 'Relevant code', 'Tool results', 'Current question'], result: ['Relevant code', 'Current question', 'Recent decisions'], context: 'Context', note: 'less overhead · more room', local: 'LOCAL', cloud: 'CLOUD', footer: 'hoshi · open source, terminal native', enable: 'Enable ECO', enabled: 'ECO enabled'
    },
    ja: {
      description: 'ローカルとクラウドのモデルに対応した、キーボード中心の軽量ターミナル AI エージェント。',
      labels: ['01 / ターミナル AI エージェント', '02 / コンセプト', '03 / VIM ネイティブ', '04 / ECO エンジン', '05 / ひとつのインターフェース', '06 / 作業に集中', '07 / はじめに'],
      headings: ['ターミナルの<br><em>速さ</em>で AI を。', 'Vim のように考え、<br><em>Hoshi で対話する。</em>', '小さなモデル。<br><em>賢いコンテキスト。</em>', 'ターミナルのままで。<br><em>集中したままで。</em>'],
      cards: ['バイナリ一つ。<br>ランタイム不要。', '読む。<br>検索。編集。実行。', '会話を<br>分岐させる。', '待たずに<br>次を予約。', 'すべてのトークンを<br>ひと目で。', 'ターミナル優先。<br>Web にも対応。'],
      vim: ['› なぜこのテストは失敗した？', '一時ディレクトリの準備前にフィクスチャが読み込まれています。', '› どう修正すればいい？', 'セットアップで先にディレクトリを作成します。'],
      stack: ['システム指示', '会話履歴', '関連コード', 'ツールの結果', '現在の質問'], result: ['関連コード', '現在の質問', '最近の決定'], context: 'コンテキスト', note: '負荷を減らし · 余白を増やす', local: 'ローカル', cloud: 'クラウド', footer: 'hoshi · オープンソース、ターミナルネイティブ', enable: 'ECO を有効化', enabled: 'ECO 有効'
    }
  }[lang];
  document.querySelector('meta[name="description"]').content = copy.description;
  document.title = {zh: 'hoshi · 让 AI 跟上终端速度', en: 'hoshi · AI at the speed of your terminal', ja: 'hoshi · ターミナルの速さで AI を'}[lang];
  document.querySelector('.tagline').textContent = {zh: 'Vim 原生 / 本地优先 / 模型无关', en: 'Vim-native / Local-first / Model-agnostic', ja: 'Vim ネイティブ / ローカル優先 / モデル非依存'}[lang];
  const fill = (selector, values, html = false) => document.querySelectorAll(selector).forEach((el, i) => { if (html) el.innerHTML = values[i]; else el.textContent = values[i]; });
  fill('.eyebrow, .section-label', copy.labels);
  fill('.hero h1, .feature-vim h2, .eco-feature h2, .install h2', copy.headings, true);
  fill('.bento h3', copy.cards, true);
  const lines = document.querySelectorAll('.vim-log > span:nth-child(even)');
  lines.forEach((el, i) => { if (i === 3) { el.firstChild.textContent = copy.vim[i]; } else el.textContent = copy.vim[i]; });
  fill('.context-stack span', copy.stack);
  fill('#context-result > span', copy.result);
  document.querySelector('#context-label').textContent = copy.context + ({zh:' · 示意',en:' · illustration',ja:' · イメージ'}[lang]);
  document.querySelector('#context-result small').textContent = copy.note;
  fill('.model-map small', [copy.local, copy.cloud]);
  document.querySelector('footer span').textContent = copy.footer;
  const eco = document.querySelector('#eco-toggle');
  function updateEco() { eco.firstChild.textContent = (eco.classList.contains('on') ? copy.enabled : copy.enable) + ' '; }
  updateEco();
  eco.addEventListener('click', updateEco);
})();
