"""Build for Windows and make the ZIP: python tools/pack.py OUTPUT.zip (needs Go and Git).

Python marks file names as UTF-8. Some ZIP programs do not, and then Windows
shows Vietnamese names wrongly.
"""
import base64, json, os, pathlib, re, shutil, subprocess, sys, tempfile, time, urllib.parse, urllib.request, zipfile

root = pathlib.Path(__file__).resolve().parent.parent
top = "Life Archive Importer/"
# The second program is the same one with a window that shows messages.
programs = {"LifeArchiveImporter.exe": "-s -w -H windowsgui", "LifeArchiveImporter-messages.exe": "-s -w"}


def guide():
    """The guide as one file, with its pictures inside."""
    def picture(m):
        return 'src="data:image/png;base64,' + base64.b64encode((root / "docs" / m[1]).read_bytes()).decode() + '"'
    return re.sub(r'src="(pictures/[^"]+)"', picture, (root / "docs" / "guide.html").read_text(encoding="utf-8"))


def build(name, flags, **env):
    subprocess.run(["go", "build", "-trimpath", "-ldflags", flags, "-o", root / "dist" / name, "."], cwd=root,
                   env={**os.environ, "CGO_ENABLED": "0", **env}, check=True)


def example(into):
    """Run the program on the made-up examples, as a user would."""
    here = root / "dist" / ("importer.exe" if os.name == "nt" else "importer")
    build(here.name, "-s -w")
    shutil.copytree(root / "samples", into / "Made-up examples")
    program = subprocess.Popen([here, "-no-window", "-port", "8765", "-data", into], stdout=subprocess.DEVNULL,
                               env={**os.environ, "TZ": "Asia/Ho_Chi_Minh"})
    direct = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def ask(path, body=None):
        r = urllib.request.Request("http://127.0.0.1:8765/api/" + path, None if body is None else json.dumps(body).encode(), {"X-Importer": "1"})
        return json.load(direct.open(r))

    try:
        for _ in range(50):
            try:
                state = ask("state")
                break
            except OSError:
                time.sleep(0.1)
        ask("import", {"Number": ask("look", {**state["Settings"], "Exports": state["Examples"], "CopyPhotos": True})["Number"]})
    finally:
        program.kill()
        program.wait()
    return into / "Output" / "Example" / "Life archive"


for name, flags in programs.items():
    build(name, flags, GOOS="windows", GOARCH="amd64")
with tempfile.TemporaryDirectory() as tmp, zipfile.ZipFile(sys.argv[1], "w", zipfile.ZIP_DEFLATED) as z:
    for name in programs:
        z.write(root / "dist" / name, top + name)
    z.writestr(top + "READ ME.txt", (root / "docs" / "read-me.md").read_text(encoding="utf-8").replace("\n", "\r\n"))
    z.writestr(top + "Guide.html", guide())
    for name in ("THIRD-PARTY-LICENSES.txt", "LICENSE"):
        z.write(root / name, top + name.removesuffix(".txt") + ".txt")
    z.write(root / "upgrade-rules.json", top + "upgrade-rules.json")
    for p in sorted((root / "samples").rglob("*")):
        if p.is_file():
            z.write(p, top + "Made-up examples/" + p.relative_to(root / "samples").as_posix())
    result = example(pathlib.Path(tmp))
    for p in sorted(result.rglob("*")):
        if p.is_file() and ".importer" not in p.relative_to(result).parts:
            name = top + "Example result/Life archive/" + p.relative_to(result).as_posix()
            if p.suffix == ".md":  # the notes name the folder that the photos were in
                text = p.read_text(encoding="utf-8").replace("file://" + urllib.parse.quote(tmp), "file:///C:/Life%20Archive%20Importer")
                z.writestr(name, text.replace(tmp, "C:/Life Archive Importer"))
            else:
                z.write(p, name)
    for name in subprocess.run(["git", "ls-files", "-z"], cwd=root, capture_output=True, check=True, text=True).stdout.split("\0"):
        if name:
            z.write(root / name, top + "Source code/" + name)
print(sys.argv[1], os.path.getsize(sys.argv[1]) // 1024, "KB")
