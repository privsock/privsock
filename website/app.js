// Download links of the latest release: release.json is written next to the
// page by website/build.sh (GitLab releases API, at deployment time). Without
// it, the links keep pointing to the project's releases page.
(function () {
  var project = document.body.dataset.project;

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
      var notes = (rel._links && rel._links.self) || project + '/-/releases';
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
})();
