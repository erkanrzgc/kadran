"""Hazır uygulamaların ve servislerin gerçek logolarını 96 piksellik WebP olarak alır.

    python scripts/vendor-app-logos.py          (Pillow ister)

Kaynak: Dashboard Icons'ın SABİT commit'i (Apache-2.0); orada olmayan uygulama
için projenin GitHub hesabındaki ya da deposundaki kendi görseli. Alınan her dosyanın kaynağı ve
özeti app-logos.json'da durur; logosu olan uygulama yeniden indirilmez.
"""

import hashlib
import io
import json
import pathlib
import urllib.error
import urllib.request

from PIL import Image

COMMIT = "a3b1928ca23eb004d33577c7473474aeb0d58bef"
ICONS = f"https://raw.githubusercontent.com/homarr-labs/dashboard-icons/{COMMIT}/"
SIZE = 96
LIMIT = 4 << 20

# Setteki adı farklı olanlar ve sette olmayanlar (gh: GitHub hesabı).
SOURCES = {
    "anythingllm": "anything-llm", "chartdb": "chart-db", "collabora": "collabora-online", "docker-registry": "docker",
    "drawio": "draw-io", "jupyterlab": "jupyter", "kafka-ui": "kafka", "mautic-lite": "mautic", "openobserve": "open-observe",
    "openvscode-server": "vscode", "redisinsight": "redis", "solr": "apache-solr", "swagger-ui": "swagger",
    "tandoor": "tandoor-recipes", "twofauth": "2fauth", "pushgateway": "prometheus", "ocis": "owncloud",
    "appsmith": "gh:appsmithorg", "casdoor": "gh:casdoor", "centrifugo": "gh:centrifugal", "drawdb": "gh:drawdb-io",
    "flagsmith": "gh:Flagsmith", "imgproxy": "gh:imgproxy", "kroki": "https://raw.githubusercontent.com/yuzutech/kroki.io/9a6d5a534962f9dcfe60488bf5713222f2e2fd87/assets/favicon-196x196.png",
    "litellm": "gh:BerriAI", "pgweb": "https://raw.githubusercontent.com/sosedoff/pgweb/e4858a16d8e032730055289596ea9059a91bca64/static/img/icon.png", "prefect": "gh:PrefectHQ", "seaweedfs": "gh:seaweedfs",
    "soketi": "gh:soketi", "sqlpad": "gh:sqlpad", "teable": "gh:teableio", "twenty": "gh:twentyhq", "unleash": "gh:Unleash",
    "zincsearch": "gh:zincsearch", "zipkin": "gh:openzipkin",
    "goatcounter": "https://raw.githubusercontent.com/arp242/goatcounter/c031008a8d28c85b36708824f23b28957e7ed262/public/favicon/apple-touch-icon.png",
    "cassandra": "apache-cassandra", "cockroachdb": "gh:cockroachdb", "dragonfly": "gh:dragonflydb", "memcached": "gh:memcached",
    "nats": "gh:nats-io", "nsq": "gh:nsqio", "pgvector": "postgresql", "postgis": "gh:postgis", "redpanda": "gh:redpanda-data",
    "timescaledb": "gh:timescale", "pulsar": "https://raw.githubusercontent.com/apache/pulsar-site/ad526db71470befbdab64b363e805e44519aa0f9/static/img/favicon.ico",
    "airflow": "apache-airflow",
    "airsonic-advanced": "airsonic",
    "answer": "apache-answer",
    "picoshare": "mtlynch-picoshare",
    "pyload-ng": "pyload",
    "arangodb": "gh:arangodb",
    "inkscape": "gh:inkscape",
    "orientdb": "gh:orientechnologies",
    "mylar3": "https://raw.githubusercontent.com/mylar3/mylar3/cdc94a44425b6f3f9cdb9b6e5f9d88ae2fee3316/data/images/mylar_logo_128x128.png",
    "darktable": "https://raw.githubusercontent.com/darktable-org/darktable/c3f5a8a1c9dedafca5921292787048f3b85d702e/data/pixmaps/256x256/darktable.png",
    "digikam": "https://raw.githubusercontent.com/KDE/digikam/33d0457e20adda97c003f3dee652a1749406ff9f/core/data/icons/apps/256-apps-digikam.png",
    "kdenlive": "https://raw.githubusercontent.com/KDE/kdenlive/d6f926692c085558126ec251a15750ba6fcf80a9/data/icons/256-apps-kdenlive.png",
    "superset": "apache-superset",
    "opensearch-dashboards": "opensearch",
    "rocketchat": "rocket-chat",
    "growthbook": "gh:growthbook",
    "langfuse": "gh:langfuse",
    "trino": "gh:trinodb",
    "temporal": "gh:temporalio",
    "weaviate": "gh:weaviate",
    "rethinkdb": "gh:rethinkdb",
    "greptimedb": "gh:GreptimeTeam",
    "ravendb": "gh:ravendb",
    "cratedb": "gh:crate",
    "dgraph": "gh:dgraph-io",
    "eventstoredb": "gh:kurrent-io",
    "immudb": "gh:codenotary",
    "libsql": "gh:tursodatabase",
    "memgraph-lab": "gh:memgraph",
    "manticore": "gh:manticoresoftware",
    "postgrest": "gh:PostgREST",
    "rqlite": "gh:rqlite",
    "automatisch": "gh:automatisch",
    "weblate": "gh:WeblateOrg",
    "continuwuity": "gh:continuwuity",
    "davos": "https://raw.githubusercontent.com/linuxserver/davos/fd3a46bffa8d221d2db88144441bda853648b0ca/src/main/resources/static/apple-touch-icon.png",
    "gokapi": "https://raw.githubusercontent.com/Forceu/Gokapi/0ff1dd9666cd7cc725ca7bb10162cdccee8cddfc/internal/webserver/web/static/defaultFavicon.png",
    "cops": "https://raw.githubusercontent.com/mikespub-org/seblucas-cops/82cfb74213b348db634a061a708664829a22cd55/images/icons/icon144.png",
    "easy-appointments": "https://raw.githubusercontent.com/alextselegidis/easyappointments/b81e68d732db079dea595b3a94cdb3ad2420c340/logo.png",
    "shynet": "https://raw.githubusercontent.com/milesmcc/shynet/ca35caba3af2b888acc990b99152c500a1c44461/images/slogo.png",
    "activemq-artemis": "https://raw.githubusercontent.com/apache/activemq-website/ccdcbf83fe63a5c6542c4e3233d8dcf056038b09/src/assets/img/activemq_logo_icon.png",
    # Bu bilgisayara kurulan uygulama; sunucu tariflerinde yok (K-207).
    "vynk": "https://raw.githubusercontent.com/erkanrzgc/vynk/3ba192dfb6b47720b43d991edb1d30f1b5f95f58/assets/vynk-icon-192.png",
    "wastebin": "https://raw.githubusercontent.com/matze/wastebin/c0ec9687ba41e8806654f34841e9a739f0264ced/assets/favicon.png",
}

# Kendi logosu bulunamayanlar.
LETTER_ONLY = {"httpbin", "ackee", "tika"}

here = pathlib.Path(__file__).resolve().parent
out = here.parent / "public" / "logos" / "apps"
record = here / "app-logos.json"


def fetch(url: str) -> bytes:
    request = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0 vendor-app-logos"})
    with urllib.request.urlopen(request, timeout=30) as response:
        return response.read(LIMIT)


def image(source: str) -> tuple[str, bytes]:
    if source.startswith("gh:"):
        url = f"https://github.com/{source[3:]}.png?size=200"
        return url, fetch(url)
    if source.startswith("https://"):
        return source, fetch(source)
    for kind in ("webp", "png"):
        url = f"{ICONS}{kind}/{source}.{kind}"
        try:
            return url, fetch(url)
        except urllib.error.HTTPError as error:
            if error.code != 404:
                raise
    raise SystemExit(f"{source}: logo bulunamadı")


def square(raw: bytes) -> bytes:
    """Kenar boşluğunu atar, oranı bozmadan kareye ortalar."""
    picture = Image.open(io.BytesIO(raw)).convert("RGBA")
    picture = picture.crop(picture.getbbox())
    picture.thumbnail((SIZE, SIZE), Image.Resampling.LANCZOS)
    if max(picture.size) < SIZE:
        ratio = SIZE / max(picture.size)
        picture = picture.resize((round(picture.width * ratio), round(picture.height * ratio)), Image.Resampling.LANCZOS)
    canvas = Image.new("RGBA", (SIZE, SIZE))
    canvas.paste(picture, ((SIZE - picture.width) // 2, (SIZE - picture.height) // 2))
    done = io.BytesIO()
    canvas.save(done, "WEBP", quality=88, method=6)
    return done.getvalue()


def main() -> None:
    # Logosu olmayanlar harfle gösterilir; kişisel hesabın fotoğrafı logo yerine konmaz.
    recipes = here.parent.parent / "internal" / "catalog"
    ids = sorted({path.stem for kind in ("apps", "services") for path in (recipes / kind).glob("*.json")} - LETTER_ONLY | {"vynk"})
    known = json.loads(record.read_text(encoding="utf-8")) if record.exists() else {}
    out.mkdir(parents=True, exist_ok=True)
    kept, missing = {}, []
    for app in ids:
        target = out / f"{app}.webp"
        if app in known and target.exists() and hashlib.sha256(target.read_bytes()).hexdigest() == known[app]["sha256"]:
            kept[app] = known[app]
            continue
        try:
            url, raw = image(SOURCES.get(app, app))
        except SystemExit:
            missing.append(app)
            continue
        done = square(raw)
        target.write_bytes(done)
        kept[app] = {"source": url, "sha256": hashlib.sha256(done).hexdigest()}
    record.write_text(json.dumps(kept, indent=2) + "\n", encoding="utf-8", newline="\n")
    size = sum(path.stat().st_size for path in out.glob("*.webp"))
    print(f"{len(kept)} logo, {size // 1024} KB; logosu yok: {missing}")


if __name__ == "__main__":
    main()
