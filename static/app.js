(function () {
  var KEY = 'gw_collapsed_sites';
  var collapsed = [];
  try { collapsed = JSON.parse(localStorage.getItem(KEY) || '[]'); } catch (e) { collapsed = []; }
  if (!Array.isArray(collapsed)) { collapsed = []; }

  function setState(block, isCollapsed) {
    block.classList.toggle('collapsed', isCollapsed);
    var btn = block.querySelector('.site-toggle');
    if (btn) {
      btn.setAttribute('aria-expanded', String(!isCollapsed));
      var name = block.getAttribute('data-site');
      btn.setAttribute('aria-label', (isCollapsed ? 'Expand ' : 'Collapse ') + name);
      btn.setAttribute('title', (isCollapsed ? 'Expand ' : 'Collapse ') + name);
    }
  }

  function updateAllLabel() {
    var btn = document.getElementById('toggleAll');
    if (!btn) { return; }
    var blocks = document.querySelectorAll('.site-block[data-site]');
    var anyExpanded = Array.prototype.some.call(blocks, function (block) {
      return !block.classList.contains('collapsed');
    });
    btn.textContent = anyExpanded ? 'Collapse all' : 'Expand all';
  }

  function apply() {
    document.querySelectorAll('.site-block[data-site]').forEach(function (block) {
      setState(block, collapsed.indexOf(block.getAttribute('data-site')) >= 0);
    });
    updateAllLabel();
  }

  window.toggleSite = function (btn) {
    var block = btn.closest('.site-block');
    if (!block) { return; }
    var site = block.getAttribute('data-site');
    var isCollapsed = !block.classList.contains('collapsed');
    setState(block, isCollapsed);
    if (isCollapsed) {
      if (collapsed.indexOf(site) < 0) { collapsed.push(site); }
    } else {
      collapsed = collapsed.filter(function (key) { return key !== site; });
    }
    try { localStorage.setItem(KEY, JSON.stringify(collapsed)); } catch (e) {}
    updateAllLabel();
  };

  window.toggleAllSites = function () {
    var blocks = Array.prototype.slice.call(document.querySelectorAll('.site-block[data-site]'));
    if (!blocks.length) { return; }
    var collapse = blocks.some(function (block) { return !block.classList.contains('collapsed'); });
    collapsed = collapse ? blocks.map(function (block) { return block.getAttribute('data-site'); }) : [];
    blocks.forEach(function (block) { setState(block, collapse); });
    try { localStorage.setItem(KEY, JSON.stringify(collapsed)); } catch (e) {}
    updateAllLabel();
  };

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', apply);
  } else {
    apply();
  }
})();

(function () {
  var KEY = 'gw_theme';

  function current() {
    return document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light';
  }

  function activeStyle() {
    return document.documentElement.getAttribute('data-style') || 'default';
  }

  function sync() {
    var theme = current();
    var style = activeStyle();
    var styles = window.__gwStyles || {};
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) {
      var c = styles[style] && styles[style][theme];
      meta.setAttribute('content', c || (theme === 'dark' ? '#0e1013' : '#ffffff'));
    }
    var btn = document.getElementById('themeToggle');
    if (btn) {
      var next = theme === 'dark' ? 'light' : 'dark';
      var label = 'Switch to ' + next + ' theme';
      btn.setAttribute('aria-label', label);
      btn.setAttribute('title', label);
    }
    document.querySelectorAll('#styleChoices input[name="style"]').forEach(function (input) {
      input.checked = input.value === style;
    });
  }

  window.toggleTheme = function () {
    var next = current() === 'dark' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', next);
    try { localStorage.setItem(KEY, next); } catch (e) {}
    sync();
  };

  document.addEventListener('change', function (e) {
    var input = e.target.closest('#styleChoices input[name="style"]');
    if (!input) { return; }
    var next = input.value || 'default';
    if (next === 'default') {
      document.documentElement.removeAttribute('data-style');
    } else {
      document.documentElement.setAttribute('data-style', next);
    }
    try { localStorage.setItem('gw_style', next); } catch (err) {}
    sync();
  });

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', sync);
  } else {
    sync();
  }
})();

async function quitGateway() {  try { await fetch('/api/quit', { method: 'POST', headers: { 'X-Gateway-Request': '1' } }); } catch (e) {}
  var main = document.querySelector('main');
  if (main) {
    main.innerHTML = '<div class="error-page"><h1>Gateway stopped</h1><p class="notice">The local server has shut down. You can close this tab.</p></div>';
  }
  document.title = 'Gateway stopped';
  try { window.open('', '_self'); window.close(); } catch (e) {}
}

async function fixRecipe(btn) {
  var tip = btn.getAttribute('data-tip') || 'Fix this page\'s recipe with opencode';
  btn.disabled = true;
  btn.setAttribute('data-tip', 'Starting opencodeÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã¢â‚¬Å¡Ãƒâ€šÃ‚Â¢ÃƒÆ’Ã†â€™Ãƒâ€šÃ‚Â¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â‚¬Å¡Ã‚Â¬Ãƒâ€¦Ã‚Â¡ÃƒÆ’Ã¢â‚¬Å¡Ãƒâ€šÃ‚Â¬ÃƒÆ’Ã†â€™ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡ÃƒÆ’Ã¢â‚¬Å¡Ãƒâ€šÃ‚Â¦');
  var target = '';
  try { target = new URLSearchParams(location.search).get('url') || ''; } catch (e) {}
  try {
    var res = await fetch('/api/fix-recipe', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Gateway-Request': '1' },
      body: JSON.stringify({ page: location.pathname + location.search, target: target })
    });
    btn.setAttribute('data-tip', res.ok ? 'opencode session started' : 'Could not start opencode');
  } catch (e) {
    btn.setAttribute('data-tip', 'Could not start opencode');
  }
  setTimeout(function () { btn.setAttribute('data-tip', tip); btn.disabled = false; }, 4000);
}

(function () {
  var myList = document.getElementById('mySites');
  var allList = document.getElementById('allSites');
  if (!myList || !allList) { return; }
  var MY_KEY = 'gw_my_providers';
  var ORDER_KEY = 'gw_site_order';
  var dragEl = null;

  function items(list) {
    return Array.prototype.slice.call(list.querySelectorAll('.site-row[data-key]'));
  }

  function keys(list) {
    return items(list).map(function (el) { return el.getAttribute('data-key'); });
  }

  function find(key) {
    return document.querySelector('.site-row[data-key="' + key + '"]');
  }

  function updateEmpty() {
    var myEmpty = document.getElementById('mySitesEmpty');
    if (myEmpty) { myEmpty.style.display = items(myList).length ? 'none' : 'block'; }
    var allEmpty = document.getElementById('allSitesEmpty');
    if (allEmpty) { allEmpty.style.display = items(allList).length ? 'none' : 'block'; }
  }

  function save() {
    var myKeys = keys(myList);
    try { localStorage.setItem(MY_KEY, JSON.stringify(myKeys)); } catch (e) {}
    try { localStorage.setItem(ORDER_KEY, JSON.stringify(myKeys)); } catch (e) {}
    updateEmpty();
  }

  function apply() {
    var saved = null;
    try { saved = JSON.parse(localStorage.getItem(MY_KEY) || 'null'); } catch (e) { saved = null; }

    if (!Array.isArray(saved)) {
      // First run: everything is in "My providers", honouring the legacy order.
      var legacy = [];
      try { legacy = JSON.parse(localStorage.getItem(ORDER_KEY) || '[]'); } catch (e) { legacy = []; }
      var ordered = [];
      if (Array.isArray(legacy)) {
        legacy.forEach(function (key) {
          var el = find(key);
          if (el && ordered.indexOf(el) < 0) { ordered.push(el); }
        });
      }
      items(allList).forEach(function (el) { if (ordered.indexOf(el) < 0) { ordered.push(el); } });
      ordered.forEach(function (el) { myList.appendChild(el); });
    } else {
      saved.forEach(function (key) {
        var el = find(key);
        if (el) { myList.appendChild(el); }
      });
    }
    save();
  }

  // Lift the actual row into a fixed floating card with a stable placeholder.
  // No clone and no visibility toggling, which is what caused the flicker.
  function startDrag(e) {
    if (!e.target.closest('.grip')) { return; }
    var row = e.target.closest('.site-row');
    if (!row) { return; }
    e.preventDefault();

    var rect = row.getBoundingClientRect();
    var offsetX = e.clientX - rect.left;
    var offsetY = e.clientY - rect.top;

    var placeholder = document.createElement('div');
    placeholder.className = 'site-placeholder';
    placeholder.style.height = rect.height + 'px';
    row.parentNode.insertBefore(placeholder, row);

    row.classList.add('drag-active');
    row.style.width = rect.width + 'px';
    row.style.left = rect.left + 'px';
    row.style.top = rect.top + 'px';
    document.body.appendChild(row);
    document.body.classList.add('dragging-provider');

    var frame = 0;
    var pendingX = e.clientX;
    var pendingY = e.clientY;

    function place(ev) {
      pendingX = ev.clientX;
      pendingY = ev.clientY;
      if (frame) { return; }
      frame = requestAnimationFrame(function () {
        frame = 0;
        row.style.left = (pendingX - offsetX) + 'px';
        row.style.top = (pendingY - offsetY) + 'px';

        if (pendingY < 80) { window.scrollBy(0, -14); }
        else if (pendingY > window.innerHeight - 80) { window.scrollBy(0, 14); }

        var under = document.elementFromPoint(pendingX, pendingY);
        var targetList = under && under.closest('.sites');
        if (!targetList) { return; }
        var targetRow = under.closest('.site-row');
        if (!targetRow || targetRow.classList.contains('drag-active')) {
          if (placeholder.parentNode !== targetList) { targetList.appendChild(placeholder); }
          return;
        }
        var r = targetRow.getBoundingClientRect();
        var cols = getComputedStyle(targetList).gridTemplateColumns.split(' ').length;
        var after = cols > 1 ? pendingX > r.left + r.width / 2 : pendingY > r.top + r.height / 2;
        targetList.insertBefore(placeholder, after ? targetRow.nextSibling : targetRow);
      });
    }

    function up() {
      document.removeEventListener('pointermove', place);
      document.removeEventListener('pointerup', up);
      document.removeEventListener('pointercancel', up);
      if (frame) { cancelAnimationFrame(frame); }

      row.classList.remove('drag-active');
      row.style.position = '';
      row.style.left = '';
      row.style.top = '';
      row.style.width = '';

      if (placeholder.parentNode) {
        placeholder.parentNode.insertBefore(row, placeholder);
        placeholder.remove();
      }
      document.body.classList.remove('dragging-provider');
      save();
    }

    document.addEventListener('pointermove', place);
    document.addEventListener('pointerup', up, { once: true });
    document.addEventListener('pointercancel', up, { once: true });
  }

  [myList, allList].forEach(function (list) {
    list.addEventListener('pointerdown', startDrag);
  });

  window.toggleEditMode = function () {
    document.body.classList.toggle('edit-mode');
    var btn = document.getElementById('editToggle');
    if (btn) { btn.textContent = document.body.classList.contains('edit-mode') ? 'Done' : 'Edit'; }
  };

  document.addEventListener('click', function (e) {
    var btn = e.target.closest('[data-move]');
    if (!btn) { return; }
    var row = btn.closest('.site-row');
    if (!row) { return; }
    var action = btn.getAttribute('data-move');
    if (action === 'add') {
      myList.appendChild(row);
      save();
    } else if (action === 'remove') {
      allList.appendChild(row);
      save();
    }
  });

  apply();
})();

// Show only the providers selected in "My providers", in that order.
(function () {
  var main = document.querySelector('main');
  if (!main) { return; }
  var blocks = Array.prototype.slice.call(main.querySelectorAll('.site-block[data-site]'));
  if (!blocks.length) { return; }

  var my = null;
  try { my = JSON.parse(localStorage.getItem('gw_my_providers') || 'null'); } catch (e) { my = null; }
  if (!Array.isArray(my)) {
    // No explicit selection yet: fall back to the legacy order list.
    var legacy = [];
    try { legacy = JSON.parse(localStorage.getItem('gw_site_order') || '[]'); } catch (e) { legacy = []; }
    my = Array.isArray(legacy) ? legacy : [];
  }

  var selected = {};
  my.forEach(function (key) { selected[key] = true; });

  var map = {};
  blocks.forEach(function (block) {
    var key = block.getAttribute('data-site');
    map[key] = block;
    if (!selected[key]) { block.style.display = 'none'; }
  });

  my.forEach(function (key) {
    if (map[key]) {
      map[key].style.display = '';
      main.appendChild(map[key]);
      delete map[key];
    }
  });

  var count = document.getElementById('dashboardCount');
  if (count) {
    var visible = blocks.filter(function (b) { return b.style.display !== 'none'; }).length;
    count.textContent = visible + (visible === 1 ? ' provider' : ' providers') + ', newest stories first.';
  }
})();

// Read tracking. A story becomes "read" only after it was clicked through from
// a card *and* the reader scrolled on the article/gallery page. The read list
// and the display mode ("grey" or "hide") are per-device localStorage.
(function () {
  var READ_KEY = 'gw_read_stories';
  var PENDING_KEY = 'gw_pending_read';
  var MODE_KEY = 'gw_read_mode';
  var MAX_READ = 800;
  var PENDING_TTL = 30 * 60 * 1000; // ignore stale click-throughs

  function loadList(key) {
    try {
      var value = JSON.parse(localStorage.getItem(key) || '[]');
      return Array.isArray(value) ? value : [];
    } catch (e) {
      return [];
    }
  }

  var read = loadList(READ_KEY);
  var seen = {};
  read.forEach(function (href) { seen[href] = true; });

  function saveRead() {
    try { localStorage.setItem(READ_KEY, JSON.stringify(read)); } catch (e) {}
  }

  function markRead(href) {
    if (!href || seen[href]) { return; }
    seen[href] = true;
    read.push(href);
    if (read.length > MAX_READ) {
      read = read.slice(-MAX_READ);
      seen = {};
      read.forEach(function (h) { seen[h] = true; });
    }
    saveRead();
  }

  function mode() {
    try { return localStorage.getItem(MODE_KEY) === 'hide' ? 'hide' : 'grey'; } catch (e) { return 'grey'; }
  }

  function setMode(value) {
    var next = value === 'hide' ? 'hide' : 'grey';
    try { localStorage.setItem(MODE_KEY, next); } catch (e) {}
    document.documentElement.setAttribute('data-read-mode', next);
    syncModeUI();
    applyListing();
  }

  function syncModeUI() {
    var current = mode();
    document.querySelectorAll('#readModeChoices input[name="readmode"]').forEach(function (input) {
      input.checked = input.value === current;
    });
    var btn = document.getElementById('readModeToggle');
    if (btn) {
      btn.textContent = current === 'hide' ? 'Show read' : 'Hide read';
      btn.setAttribute('aria-pressed', current === 'hide' ? 'true' : 'false');
    }
  }

  function updateDashboardCount() {
    var count = document.getElementById('dashboardCount');
    if (!count) { return; }
    var visible = Array.prototype.filter.call(document.querySelectorAll('.site-block[data-site]'), function (block) {
      return block.style.display !== 'none' && !block.classList.contains('all-read');
    }).length;
    count.textContent = visible + (visible === 1 ? ' provider' : ' providers') + ', newest stories first.';
  }

  function applyListing() {
    var hide = mode() === 'hide';
    // Keep the document attribute in sync even when this page was restored
    // from the back/forward cache (the inline <head> script does not re-run).
    document.documentElement.setAttribute('data-read-mode', hide ? 'hide' : 'grey');
    document.querySelectorAll('a[href^="/view?url="]').forEach(function (a) {
      var card = a.closest('.story, .story-row');
      if (!card) { return; }
      card.classList.toggle('read', !!seen[a.getAttribute('href')]);
    });

    // Hide containers (and whole dashboard site blocks) that have no unread
    // cards left, so hide mode doesn't leave empty headings behind.
    document.querySelectorAll('.hero, .grid-stories, .grid-rows, .section, .site-block').forEach(function (el) {
      var cards = el.querySelectorAll('.story, .story-row');
      if (!cards.length) {
        el.classList.remove('all-read');
        return;
      }
      var hasUnread = Array.prototype.some.call(cards, function (card) {
        return !card.classList.contains('read');
      });
      el.classList.toggle('all-read', hide && !hasUnread);
    });
    updateDashboardCount();
  }

  // Remember which card was clicked; the article page confirms the visit once
  // the reader scrolls.
  document.addEventListener('click', function (e) {
    var a = e.target.closest('a[href^="/view?url="]');
    if (!a || !a.closest('.story, .story-row')) { return; }
    var href = a.getAttribute('href');
    var now = Date.now();
    var pending = loadList(PENDING_KEY).filter(function (p) {
      return p && p.href && (!p.at || now - p.at < PENDING_TTL);
    }).filter(function (p) { return p.href !== href; });
    pending.push({ href: href, at: now });
    if (pending.length > 20) { pending = pending.slice(-20); }
    try { localStorage.setItem(PENDING_KEY, JSON.stringify(pending)); } catch (err) {}
  }, true);

  // Confirm the pending click once the article/gallery page has been scrolled.
  var page = document.querySelector('.article, .gallery-page');
  if (page) {
    var confirmed = false;
    var ticking = false;

    function confirmPending() {
      var target = '';
      try {
        var current = new URL(location.href);
        var pending = loadList(PENDING_KEY);
        var now = Date.now();
        for (var i = pending.length - 1; i >= 0; i--) {
          var p = pending[i];
          if (!p || !p.href || (p.at && now - p.at >= PENDING_TTL)) { continue; }
          try {
            var link = new URL(p.href, location.origin);
            if (link.searchParams.get('url') === current.searchParams.get('url')) {
              target = p.href;
              break;
            }
          } catch (err) {}
        }
      } catch (err) {}

      if (!target) { return; }
      markRead(target);
      var rest = loadList(PENDING_KEY).filter(function (p) { return p && p.href !== target; });
      try { localStorage.setItem(PENDING_KEY, JSON.stringify(rest)); } catch (err) {}
    }

    function check() {
      ticking = false;
      if (confirmed) { return; }
      if (window.scrollY <= 0) { return; }
      confirmed = true;
      confirmPending();
    }

    function gesture() {
      if (confirmed) { return; }
      confirmed = true;
      confirmPending();
    }

    window.addEventListener('scroll', function () {
      if (ticking) { return; }
      ticking = true;
      window.requestAnimationFrame(check);
    }, { passive: true });
    window.addEventListener('wheel', function (e) {
      if (e.deltaX !== 0 || e.deltaY !== 0) { gesture(); }
    }, { passive: true });
    window.addEventListener('touchmove', gesture, { passive: true });
    window.requestAnimationFrame(check);
  }

  function refreshReadState() {
    syncModeUI();
    applyListing();
  }

  window.addEventListener('pageshow', refreshReadState);
  window.addEventListener('storage', function (e) {
    if (e.key === MODE_KEY) { refreshReadState(); }
  });

  document.querySelectorAll('#readModeChoices input[name="readmode"]').forEach(function (input) {
    input.addEventListener('change', function () { setMode(input.value); });
  });

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', refreshReadState);
  } else {
    refreshReadState();
  }

  window.setReadMode = setMode;
  window.toggleReadMode = function () { setMode(mode() === 'hide' ? 'grey' : 'hide'); };
})();
// Live-stories setting: apply as soon as a choice is made. Read-mode radios
// are handled locally above and must not submit the form.
document.querySelectorAll('.settings input[type=radio][name="live"]').forEach(function (r) {
  r.addEventListener('change', function () { if (r.form) { r.form.submit(); } });
});

// Devices admin page (localhost only).
(function () {
  function call(body) {
    return fetch('/api/devices', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Gateway-Request': '1' },
      body: JSON.stringify(body)
    });
  }
  document.addEventListener('click', function (e) {
    var btn = e.target.closest('[data-device-action]');
    if (!btn) { return; }
    var row = btn.closest('.device');
    btn.disabled = true;
    call({ action: btn.getAttribute('data-device-action'), id: row.getAttribute('data-id') })
      .then(function () { location.reload(); })
      .catch(function () { btn.disabled = false; });
  });
  function saveDeviceName(input) {
    var row = input.closest('.device');
    if (!row) { return; }
    var value = input.value.trim();
    if (input.dataset.savedValue === value) { return; }
    input.dataset.savedValue = value;
    var status = row.querySelector('.device-name-status');
    if (status) { status.textContent = 'Saving…'; }
    call({ action: 'rename', id: row.getAttribute('data-id'), name: value })
      .then(function (r) {
        if (!r.ok) { throw new Error('rename failed'); }
        if (status) { status.textContent = 'Saved'; }
        setTimeout(function () { if (status) { status.textContent = ''; } }, 1800);
      })
      .catch(function () {
        input.dataset.savedValue = '';
        if (status) { status.textContent = 'Could not save'; }
      });
  }

  document.addEventListener('change', function (e) {
    var input = e.target.closest('[data-device-rename]');
    if (!input) { return; }
    saveDeviceName(input);
  });

  document.addEventListener('keydown', function (e) {
    var input = e.target.closest('[data-device-rename]');
    if (input && e.key === 'Enter') {
      e.preventDefault();
      input.blur();
    }
  });
})();

// Devices page: reflect newly pending/approved devices without a manual reload.
(function () {
  if (location.pathname !== '/devices') { return; }
  var signature = null;
  function poll() {
    fetch('/api/devices/pending', { headers: { 'Accept': 'application/json' }, cache: 'no-store' })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (data) {
        if (!data) { return; }
        if (signature === null) { signature = data.signature; return; }
        if (data.signature !== signature) { location.reload(); }
      })
      .catch(function () {});
  }
  poll();
  setInterval(poll, 5000);
})();
// Provider requests: submit a request; localhost can launch the recipe agent.
(function () {
  var form = document.getElementById('requestForm');
  if (!form) { return; }
  var status = document.getElementById('requestStatus');
  form.addEventListener('submit', function (e) {
    e.preventDefault();
    var data = new FormData(form);
    var body = JSON.stringify({ url: data.get('url'), name: data.get('name'), note: data.get('note') });
    fetch('/api/provider-request', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Gateway-Request': '1' },
      body: body
    }).then(function (r) {
      if (!r.ok) { throw new Error(); }
      location.reload();
    }).catch(function () {
      if (status) { status.hidden = false; status.textContent = 'Could not send the request.'; }
    });
  });

  document.addEventListener('click', function (e) {
    var btn = e.target.closest('[data-request-action]');
    if (!btn) { return; }
    var row = btn.closest('.request');
    if (!row) { return; }
    var action = btn.getAttribute('data-request-action');
    if (action === 'create' && !confirm('Start an opencode agent to create this provider?')) { return; }
    btn.disabled = true;
    fetch('/api/provider-request/action', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Gateway-Request': '1' },
      body: JSON.stringify({ id: row.getAttribute('data-id'), action: action })
    }).then(function (r) {
      if (!r.ok) { throw new Error(); }
      location.reload();
    }).catch(function () {
      btn.disabled = false;
      alert('Action failed.');
    });
  });
})();
// Copy-to-clipboard buttons (devices page LAN URLs). Falls back to a hidden
// textarea because the Clipboard API needs a secure context (LAN IPs are not).
(function () {
  document.addEventListener('click', function (e) {
    var btn = e.target.closest('[data-copy]');
    if (!btn) { return; }
    var text = btn.getAttribute('data-copy');
    var original = btn.textContent;
    function done(ok) {
      btn.textContent = ok ? 'Copied' : 'Copy failed';
      setTimeout(function () { btn.textContent = original; }, 1500);
    }
    function fallback() {
      var ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      var ok = false;
      try { ok = document.execCommand('copy'); } catch (err) {}
      document.body.removeChild(ta);
      done(ok);
    }
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(function () { done(true); }, fallback);
    } else {
      fallback();
    }
  });
})();
// Never follow the card link when the tap/drag started on the grip.
document.addEventListener('click', function (e) {
  if (e.target.closest && e.target.closest('.grip')) { e.preventDefault(); }
}, true);
// Gallery lightbox: full-screen, snap-scrolling stack starting at the clicked image.
(function () {
  var lightbox = document.getElementById('lightbox');
  if (!lightbox) { return; }
  var scroller = document.getElementById('lightboxScroll');

  function close() {
    lightbox.hidden = true;
    document.body.classList.remove('lightbox-open');
  }

  document.addEventListener('click', function (e) {
    var open = e.target.closest('.gallery-open');
    if (open) {
      var index = parseInt(open.getAttribute('data-index'), 10) || 0;
      lightbox.hidden = false;
      document.body.classList.add('lightbox-open');
      var item = scroller.children[index];
      if (item) { scroller.scrollTop = item.offsetTop; }
      return;
    }
    if (e.target === lightbox || e.target.closest('.lightbox-close')) { close(); }
  });

  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && !lightbox.hidden) { close(); }
  });
})();
// Save for later: server-side copies in data/saved/, one bucket per device.
(function () {
  var byHref = {};
  var byURL = {};
  var byID = {};

  function setMaps(items) {
    byHref = {}; byURL = {}; byID = {};
    (items || []).forEach(function (item) {
      if (!item || !item.id) { return; }
      byID[item.id] = item;
      if (item.view_href) { byHref[item.view_href] = item; }
      if (item.source_url) { byURL[item.source_url] = item; }
    });
    refresh();
  }

  function refresh() {
    document.querySelectorAll('[data-save-href]').forEach(function (btn) {
      var item = byHref[btn.getAttribute('data-save-href')];
      var saved = !!item;
      btn.classList.toggle('saved', saved);
      btn.classList.remove('saving');
      btn.disabled = false;
      var label = saved ? 'Remove from saved' : 'Save for later';
      btn.setAttribute('aria-label', label);
      btn.title = label;
    });
    document.querySelectorAll('[data-save-url]').forEach(function (btn) {
      var savedId = btn.getAttribute('data-saved-id');
      var item = byURL[btn.getAttribute('data-save-url')] || (savedId ? byID[savedId] : null);
      var saved = !!item;
      btn.classList.toggle('saved', saved);
      btn.classList.remove('saving');
      btn.disabled = false;
      btn.textContent = saved ? 'Saved' : 'Save for later';
      btn.setAttribute('aria-label', saved ? 'Remove from saved' : 'Save for later');
      if (saved && item && item.id) {
        btn.setAttribute('data-saved-id', item.id);
      } else if (!saved) {
        btn.removeAttribute('data-saved-id');
      }
    });
  }

  function request(body) {
    return fetch('/api/saved', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Gateway-Request': '1' },
      body: JSON.stringify(body)
    }).then(function (r) {
      if (!r.ok) { throw new Error('save request failed'); }
      return r.json();
    });
  }

  function save(body, btn) {
    if (btn) { btn.classList.add('saving'); btn.disabled = true; }
    return request(body).then(function (data) {
      setMaps(Object.keys(byID).map(function (id) { return byID[id]; }).concat([{
        id: data.id,
        view_href: data.view_href,
        source_url: data.source_url
      }]));
    }).catch(function (err) {
      if (btn) {
        btn.classList.remove('saving');
        btn.disabled = false;
        btn.title = 'Could not save this article';
      }
      throw err;
    });
  }

  function remove(id, btn) {
    if (!id) { return Promise.resolve(); }
    if (btn) { btn.disabled = true; }
    return request({ action: 'delete', id: id }).then(function () {
      var next = Object.keys(byID).map(function (key) { return byID[key]; }).filter(function (item) {
        return item.id !== id;
      });
      setMaps(next);
    });
  }

  document.addEventListener('click', function (e) {
    var cardBtn = e.target.closest('[data-save-href]');
    if (cardBtn) {
      e.preventDefault();
      e.stopPropagation();
      var href = cardBtn.getAttribute('data-save-href');
      var existing = byHref[href];
      if (existing) {
        remove(existing.id, cardBtn).catch(function () {
          cardBtn.disabled = false;
        });
      } else {
        save({ action: 'save', href: href }, cardBtn).catch(function () {});
      }
      return;
    }

    var articleBtn = e.target.closest('[data-save-url]');
    if (articleBtn) {
      e.preventDefault();
      var url = articleBtn.getAttribute('data-save-url');
      var savedId = articleBtn.getAttribute('data-saved-id');
      var item = byURL[url] || (savedId ? (byID[savedId] || { id: savedId }) : null);
      if (item) {
        remove(item.id, articleBtn).catch(function () {
          articleBtn.disabled = false;
        });
      } else {
        save({ action: 'save', url: url }, articleBtn).catch(function () {});
      }
      return;
    }

    var removeBtn = e.target.closest('[data-saved-id]');
    if (removeBtn && removeBtn.classList.contains('saved-remove')) {
      e.preventDefault();
      e.stopPropagation();
      var id = removeBtn.getAttribute('data-saved-id');
      remove(id, removeBtn).then(function () {
        var row = removeBtn.closest('.saved-row');
        if (row) { row.remove(); }
        if (!document.querySelector('.saved-row')) { location.reload(); }
      }).catch(function () {
        removeBtn.disabled = false;
      });
    }
  }, true);

  function load() {
    fetch('/api/saved', { headers: { 'Accept': 'application/json' }, cache: 'no-store' })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (data) { setMaps(data && data.items ? data.items : []); })
      .catch(function () {});
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', load);
  } else {
    load();
  }
})();

// PWA: register the root-scoped service worker where it can work (HTTPS or
// localhost). LAN HTTP still works as a normal page, just without install.
(function () {
  if (!('serviceWorker' in navigator)) { return; }
  var host = location.hostname;
  var secure = location.protocol === 'https:' || host === 'localhost' || host === '127.0.0.1';
  if (!secure) { return; }
  window.addEventListener('load', function () {
    navigator.serviceWorker.register('/sw.js').catch(function () {});
  });
})();
