// Privilege Socket website: download links of the latest release, screenshot
// switches, gallery and lightbox, reveal on scroll. No dependency.
(function () {
  var doc = document.documentElement;
  doc.classList.add('js');
  var project = document.body.dataset.project;

  // ------------------------------------------------------------------ release
  // release.json is written next to the page by website/build.sh (GitLab
  // releases API, at deployment time). Without it, the links keep pointing to
  // the project's releases page.

  function detectOS() {
    var p = ((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || navigator.userAgent || '').toLowerCase();
    if (p.indexOf('win') >= 0) return 'windows';
    if (p.indexOf('mac') >= 0) return 'macos';
    if (p.indexOf('linux') >= 0 || p.indexOf('x11') >= 0) return 'linux';
    return '';
  }
  var names = { windows: 'Windows', macos: 'macOS', linux: 'Linux' };

  // Highlight the visitor's platform and point the main button to it.
  var os = detectOS();
  var card = os && document.querySelector('.platform[data-os="' + os + '"]');
  if (card) {
    card.classList.add('recommended');
    document.getElementById('cta-download').textContent = 'Download for ' + names[os];
  }

  // Copy buttons of the commands (macOS quarantine flag).
  document.querySelectorAll('[data-copy]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      var text = document.getElementById(btn.getAttribute('data-copy')).textContent;
      var done = function () {
        btn.textContent = 'Copied';
        setTimeout(function () { btn.textContent = 'Copy'; }, 1500);
      };
      if (navigator.clipboard) navigator.clipboard.writeText(text).then(done, function () {});
    });
  });

  fetch('release.json', { cache: 'no-store' })
    .then(function (r) { return r.ok ? r.json() : null; })
    .then(function (rel) {
      if (!rel || !rel.tag_name) return;
      var links = (rel.assets && rel.assets.links) || [];
      document.querySelectorAll('[data-asset]').forEach(function (a) {
        var suffix = a.getAttribute('data-asset');
        var link = links.find(function (l) { return (l.url || '').indexOf(suffix) >= 0; });
        if (link) a.href = link.direct_asset_url || link.url;
      });
      var date = rel.released_at ? new Date(rel.released_at).toLocaleDateString('en', { year: 'numeric', month: 'long', day: 'numeric' }) : '';
      var notes = (rel._links && rel._links.self) || (document.body.getAttribute('data-releases') || project + '/-/releases');
      document.getElementById('release-info').innerHTML =
        'Latest version: <strong>' + escapeHtml(rel.tag_name) + '</strong>' + (date ? ', released ' + date : '') +
        ' · <a href="' + escapeHtml(notes) + '">release notes</a>';
      document.getElementById('cta-meta').textContent = 'Version ' + rel.tag_name + ' · Free and open source · macOS, Windows and Linux';
      if (card) {
        var main = card.querySelector('[data-asset]');
        document.getElementById('cta-download').href = main.href;
      }
    })
    .catch(function () {});

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  // ------------------------------------------------------------------ screenshots
  // Captured from the real interface with fictional data
  // (website/screenshots/capture.sh): <name>-<theme>.webp and an 800 px
  // <name>-<theme>-thumb.webp in assets/screens/.

  var shots = [
    ['rdp', 'Remote desktop in a tab', 'Embedded RDP, sharp on HiDPI displays', 'A Windows remote desktop session open in a tab, next to the tree of PAM targets.'],
    ['tiles', 'Sessions side by side', 'A remote desktop and a terminal in tiles', 'A remote desktop session on the left and an SSH terminal on the right, in tiles of the main window.'],
    ['detached', 'Detached session window', 'The same session in its own window', 'A remote desktop session detached into its own window, with its session bar.'],
    ['home', 'Home', 'Open sessions, favourites, recents', 'Home view: active sessions, favourites and recently used targets, next to the tree of two PAM tenants.'],
    ['login', 'Sign-in', 'Password, push, OTP or your identity provider', 'Sign-in screen asking for the PAM username and password.'],
    ['connection-menu', 'Connection detail', 'One Open button, one menu for the rest', 'The detail of a connection with its menu open on "Add to view".'],
    ['ssh', 'SSH terminal', 'OpenSSH or the built-in engine', 'An SSH terminal tab on a Linux server showing service status and logs.'],
    ['sftp', 'File transfer', 'Two panes and a transfer queue', 'The SFTP tab: local files on the left, server files on the right, transfer queue below.'],
    ['db-console', 'SQL console', 'Explorer, completion, result grid', 'A PostgreSQL tab: explorer on the left, an SQL console with a query and its result grid.'],
    ['db-editor', 'Data editor', 'Filter, sort, edit, commit at once', 'The data editor of a table: paging, filter, sort and editable rows.'],
    ['views', 'Custom views', 'Your own sections and order', 'An "On-call" custom view in the sidebar, with sections Front end, Data, Windows and Operations.'],
    ['access-requests', 'My access requests', 'Pending, approved, rejected, expired', 'My access requests: one awaiting approval, one approved, one rejected and one expired.'],
    ['access-request-dialog', 'Request access', 'Justification and period', 'Access request dialog with a justification and a period.'],
    ['psm', 'PSM session window', 'The HTML5 gateway, isolated in its own window', "A vaulted Windows account opened through PSM: the platform's HTML5 gateway in its session window, over the application."],
    ['notifications', 'Notifications', 'Filter, search and copy the history', 'The notifications panel with successes, information, warnings and errors, each with its source.'],
    ['stepper', 'Connection steps', 'Authentication, PAM gateway, session', 'A connection in progress: authentication done, PAM gateway in progress, remote desktop next.'],
    ['settings', 'Settings', 'RDP, SSH, databases, PAM networks', 'The settings dialog on the RDP page: session display, resolution, PSM and PAM authentication.'],
  ];
  var dark = window.matchMedia('(prefers-color-scheme: dark)');
  var src = function (name, theme, thumb) { return 'assets/screens/' + name + '-' + theme + (thumb ? '-thumb' : '') + '.webp'; };
  var indexOf = function (name) {
    for (var i = 0; i < shots.length; i++) if (shots[i][0] === name) return i;
    return 0;
  };

  // Gallery.
  var list = document.getElementById('gallery-list');
  shots.forEach(function (s, i) {
    var li = document.createElement('li');
    li.innerHTML =
      '<button type="button" data-index="' + i + '" aria-label="Enlarge: ' + escapeHtml(s[1]) + '">' +
      '<picture><source srcset="' + src(s[0], 'dark', true) + '" media="(prefers-color-scheme: dark)">' +
      '<img src="' + src(s[0], 'light', true) + '" alt="' + escapeHtml(s[3]) + '" width="800" height="500" loading="lazy" decoding="async"></picture>' +
      '<span class="g-title">' + escapeHtml(s[1]) + '<span class="g-sub">' + escapeHtml(s[2]) + '</span></span></button>';
    list.appendChild(li);
  });
  list.addEventListener('click', function (e) {
    var b = e.target.closest('button[data-index]');
    if (b) openLightbox(Number(b.dataset.index), b);
  });

  // Switches of the feature screenshots.
  document.querySelectorAll('[data-shots]').forEach(function (fig) {
    var frame = fig.querySelector('.frame');
    var img = frame.querySelector('img');
    var source = frame.querySelector('source');
    fig.querySelectorAll('.switch button').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var name = btn.dataset.shot;
        if (frame.dataset.open === name) return;
        fig.querySelectorAll('.switch button').forEach(function (b) { b.setAttribute('aria-pressed', String(b === btn)); });
        fig.classList.add('swapping');
        var next = new Image();
        next.src = src(name, dark.matches ? 'dark' : 'light');
        var swap = function () {
          source.srcset = src(name, 'dark');
          img.src = src(name, 'light');
          img.alt = btn.dataset.alt || '';
          frame.dataset.open = name;
          fig.classList.remove('swapping');
        };
        (next.decode ? next.decode() : Promise.resolve()).then(swap, swap);
      });
    });
  });
  document.querySelectorAll('.frame[data-open]').forEach(function (frame) {
    frame.addEventListener('click', function () { openLightbox(indexOf(frame.dataset.open), frame); });
  });

  // ------------------------------------------------------------------ lightbox

  var box = document.getElementById('lightbox');
  var boxImg = document.getElementById('lightbox-img');
  var boxCaption = document.getElementById('lightbox-caption');
  var boxCount = document.getElementById('lightbox-count');
  var current = 0;
  var opener = null;

  function show(i) {
    current = (i + shots.length) % shots.length;
    var s = shots[current];
    boxImg.src = src(s[0], dark.matches ? 'dark' : 'light');
    boxImg.alt = s[3];
    boxCaption.textContent = s[1] + ' — ' + s[2];
    boxCount.textContent = current + 1 + ' / ' + shots.length;
  }

  function openLightbox(i, from) {
    opener = from || null;
    show(i);
    if (typeof box.showModal === 'function') {
      box.showModal();
      box.querySelector('[data-lb="close"]').focus();
    } else {
      window.open(boxImg.src, '_blank', 'noopener');
    }
  }

  box.addEventListener('click', function (e) {
    var b = e.target.closest('[data-lb]');
    if (b) {
      var action = b.dataset.lb;
      if (action === 'close') box.close();
      else show(current + (action === 'next' ? 1 : -1));
    } else if (e.target === box) {
      box.close(); // click outside the image
    }
  });
  box.addEventListener('keydown', function (e) {
    if (e.key === 'ArrowRight') { show(current + 1); e.preventDefault(); }
    else if (e.key === 'ArrowLeft') { show(current - 1); e.preventDefault(); }
  });
  // Escape closes the dialog natively; the focus goes back to what opened it.
  box.addEventListener('close', function () {
    if (opener) opener.focus();
  });

  // ------------------------------------------------------------------ page

  var nav = document.querySelector('.nav');
  var onScroll = function () { nav.classList.toggle('scrolled', window.scrollY > 8); };
  window.addEventListener('scroll', onScroll, { passive: true });
  onScroll();

  // Sections fade in once when they enter the viewport (only with motion
  // allowed, see style.css; everything is visible without JavaScript).
  var reveals = document.querySelectorAll('.reveal');
  if ('IntersectionObserver' in window) {
    var io = new IntersectionObserver(function (entries) {
      entries.forEach(function (en) {
        if (en.isIntersecting) {
          en.target.classList.add('visible');
          io.unobserve(en.target);
        }
      });
    }, { rootMargin: '0px 0px -8% 0px', threshold: 0.08 });
    reveals.forEach(function (el) { io.observe(el); });
  } else {
    reveals.forEach(function (el) { el.classList.add('visible'); });
  }
})();
