#!/usr/bin/env python3
"""Translation catalogs of Privilege Socket.

The code uses text keys ("namespace.name", e.g. "db.cancel_query_failed") in
t('...') calls (frontend) and i18n.T / Tf / Errorf / Error("...") calls (Go),
translated by the catalogs (French is the reference language):

  frontend/src/i18n/<lang>.json   interface
  internal/i18n/locales/<lang>.json   messages from the Go side

  scripts/i18n.py extract   add the new keys (empty) to every catalog, drop the obsolete ones
  scripts/i18n.py check     fail on a missing or invalid key / translation, or on a French
                            text with a plain space before ? ! ; : » or after « (used by the CI)
  scripts/i18n.py typography  put the no-break spaces of French typography in the French catalogs
  scripts/i18n.py lint      list French-looking literals not passed to t() / i18n
"""
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
LANGS = ["fr", "en", "de", "es", "it"]
REFERENCE = "fr"  # placeholders of the other languages must match it
KEY = re.compile(r"^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$")

FRONT_DIR = ROOT / "frontend" / "src"
FRONT_CATALOGS = FRONT_DIR / "i18n"
GO_CATALOGS = ROOT / "internal" / "i18n" / "locales"

# t('...'), t("..."), t(`...`) — first argument, a literal.
FRONT_CALL = re.compile(r"""(?<![\w.$])t\(\s*(?:'((?:\\.|[^'\\])*)'|"((?:\\.|[^"\\])*)"|`((?:\\.|[^`\\$])*)`)""", re.S)
# i18n.T("..."), i18n.Tf(`...`, ...), i18n.Errorf, i18n.Error
GO_CALL = re.compile(r"""i18n\.(?:T|Tf|Errorf|Error)\(\s*(?:"((?:\\.|[^"\\])*)"|`([^`]*)`)""", re.S)

ESCAPES = {"n": "\n", "t": "\t", "r": "\r", "0": "\0"}


def unescape(s):
    return re.sub(r"\\(.)", lambda m: ESCAPES.get(m.group(1), m.group(1)), s)


def front_files():
    for p in sorted(FRONT_DIR.rglob("*")):
        if p.suffix in (".ts", ".tsx") and "i18n" not in p.parts and ".test." not in p.name:
            yield p


def go_files():
    for p in sorted(ROOT.rglob("*.go")):
        rel = p.relative_to(ROOT).parts
        if rel[0] in ("third_party", "frontend", "build") or p.name.endswith("_test.go"):
            continue
        if rel[:2] == ("internal", "i18n"):
            continue
        yield p


def keys(files, pattern):
    found = {}
    for p in files:
        text = p.read_text(encoding="utf-8")
        for m in pattern.finditer(text):
            raw = next(g for g in m.groups() if g is not None)
            key = unescape(raw)
            line = text.count("\n", 0, m.start()) + 1
            found.setdefault(key, f"{p.relative_to(ROOT)}:{line}")
    return found


def load(path):
    return json.loads(path.read_text(encoding="utf-8")) if path.exists() else {}


def save(path, data):
    path.write_text(json.dumps(dict(sorted(data.items(), key=lambda kv: kv[0].lower())), ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def sets():
    return [
        ("interface", FRONT_CATALOGS, keys(front_files(), FRONT_CALL)),
        ("go", GO_CATALOGS, keys(go_files(), GO_CALL)),
    ]


def extract():
    for name, folder, found in sets():
        for k, where in found.items():
            if not KEY.match(k):
                print(f"{name}: clé invalide ({where}) : {k!r}")
        for lang in LANGS:
            path = folder / f"{lang}.json"
            cat = load(path)
            obsolete = [k for k in cat if k not in found]
            new = {k: cat.get(k, "") for k in found}
            save(path, new)
            missing = sum(1 for v in new.values() if not v)
            print(f"{name} {lang}: {len(new)} clés, {missing} à traduire, {len(obsolete)} supprimées")


def placeholders(s):
    return sorted(re.findall(r"\{\w+\}|%[-+# 0]*[\d.]*[vsdqwxXftT%]", s))


# French typography: a no-break space before the high punctuation and inside
# the guillemets (a plain space lets "?" wrap alone onto the next line):
# narrow (U+202F) before ? ! ; and around » «… guillemets, U+00A0 before ":".
FRENCH_PLAIN_SPACE = re.compile(r" (?=[?!;:»])|(?<=«) ")
FRENCH_SPACES = {"?": "\u202f", "!": "\u202f", ";": "\u202f", "»": "\u202f", ":": "\u00a0"}


def french_typography(text):
    """The text with no-break spaces where French typography wants them."""
    text = re.sub(r" ([?!;:»])", lambda m: FRENCH_SPACES[m.group(1)] + m.group(1), text)
    return text.replace("« ", "«\u202f")


def typography():
    for name, folder, _ in sets():
        path = folder / "fr.json"
        cat = load(path)
        fixed = {k: french_typography(v) for k, v in cat.items()}
        changed = sum(1 for k in cat if cat[k] != fixed[k])
        save(path, fixed)
        print(f"{name} fr: {changed} texte(s) corrigé(s)")


def check():
    errors = 0
    for name, folder, found in sets():
        for k, where in found.items():
            if not KEY.match(k):
                print(f"{name}: clé invalide ({where}) : {k!r}")
                errors += 1
        ref = load(folder / f"{REFERENCE}.json")
        for lang in LANGS:
            cat = load(folder / f"{lang}.json")
            for k, where in found.items():
                v = cat.get(k)
                if not v:
                    print(f"{name} {lang}: traduction manquante ({where}) : {k!r}")
                    errors += 1
                elif ref.get(k) and placeholders(v) != placeholders(ref[k]):
                    print(f"{name} {lang}: paramètres différents de {REFERENCE} ({where}) : {k!r} → {v!r}")
                    errors += 1
            for k in cat:
                if k not in found:
                    print(f"{name} {lang}: clé obsolète : {k!r}")
                    errors += 1
            if lang == "fr":
                for k, v in cat.items():
                    if FRENCH_PLAIN_SPACE.search(v):
                        print(f"{name} fr: espace normale avant ? ! ; : » ou après « (scripts/i18n.py typography) : {k!r} → {v!r}")
                        errors += 1
    if errors:
        print(f"{errors} problème(s) — lancez scripts/i18n.py extract puis traduisez")
        sys.exit(1)
    print("catalogues complets")


FRENCH = re.compile(r"[éèêàâùûîôçœÉÈÀÇ«»]|\b(le|la|les|des|une|du|aux|pour|dans|avec|sans|impossible|connexion|fichier|dossier|session|serveur)\b", re.I)


def lint():
    literal = re.compile(r"""'((?:\\.|[^'\\])*)'|"((?:\\.|[^"\\])*)"|`((?:\\.|[^`\\])*)`|>([^<>{}]+)<""")
    for p in list(front_files()) + list(go_files()):
        for n, line in enumerate(p.read_text(encoding="utf-8").splitlines(), 1):
            s = line.strip()
            if s.startswith(("//", "*", "/*", "#")):
                continue
            for m in literal.finditer(line):
                text = next(g for g in m.groups() if g is not None)
                if not FRENCH.search(text) or not re.search(r"[A-Za-zÀ-ÿ]{3}", text):
                    continue
                before = line[: m.start()]
                if re.search(r"(?<![\w.$])t\(\s*$", before) or re.search(r"i18n\.\w+\(\s*$", before):
                    continue
                print(f"{p.relative_to(ROOT)}:{n}: {text.strip()[:90]}")


if __name__ == "__main__":
    {"extract": extract, "check": check, "typography": typography, "lint": lint}.get(sys.argv[1] if len(sys.argv) > 1 else "", lambda: print(__doc__))()
