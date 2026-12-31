# Life Archive Importer

Turns the exports of Claude, ChatGPT and Facebook, and folders with photos, into dated, linked
Markdown notes for [Obsidian](https://obsidian.md). One Windows program, offline, with fixed rules
and no AI. You see every note before it is written, and every import can be undone.

![The preview: a list of chats on the left, one chat on the right](docs/pictures/preview.png)

Everything in the pictures and examples is made up.

## What it does

- **Chats:** one note for each longer chat, and month and topic notes that link to them. Short chats
  stay in the month note.
- **Messages and people:** Messenger chats become a note for each person and group. They stay in one
  folder, `Private`, and notes outside it never name what is inside. "Make a copy to share" leaves
  that folder out.
- **Photos:** listed by day, with exact copies found by their contents. The photos themselves are
  never moved, changed or deleted.
- **Repeated exports:** a newer export adds only what is new or changed. What you wrote below a
  note's last line stays, and a note you edited, moved or deleted is left alone.
- **Secrets:** passwords, keys and card numbers of the usual kinds are taken out. It cannot find
  every one, so look before you share a note.
- **Safe text:** links, tags, tasks and queries inside old chats become plain text, so they do not
  change your graph, tag list or task list.

It never changes an export. By default it does not touch your vault either: the notes go to a
folder of their own and into a ZIP. If you let it write into the vault, it makes a backup of the
whole vault first and writes only inside `Life archive`.

    Life archive/
      Life archive home.md            start here
      Months/Archive 2026-12.md
      Topics/Archive topic Music.md
      Chats/2026-12/2026-12-12 Song ideas for the guitar.md
      Private/                        people, groups, messages, photos

## Get it

If there is a ZIP under Releases, unzip it outside your vault and start `LifeArchiveImporter.exe`.
Otherwise build the same ZIP with Go 1.27 or newer, Git and Python:

    python tools/pack.py "Life Archive Importer.zip"

Then choose "Try it with made-up examples". The ZIP also holds a guide with pictures and a
finished example. The program is not signed, so Windows may warn once.

How to use it step by step: [docs/read-me.md](docs/read-me.md), the text that comes with the ZIP.

## Work on it

    go test .                                    all tests, a few seconds
    go run . -no-window -port 8123 -data DIR     the page at http://127.0.0.1:8123/

- [docs/design.md](docs/design.md): the rules it must not break, and why it is built this way
- [PROGRESS.md](PROGRESS.md): where things are, what was tested, known limits

The hard part is not reading the exports. It is replacing notes that an editor may be saving at the
same moment. [store.go](store.go) and [during_test.go](during_test.go) show how that is done without
losing a line.

## Not tested yet

- **Real exports.** None of these services documents its format. The program was built from public
  descriptions and made-up files. What it does not know is counted and shown, not dropped.
- **A real Windows PC and Obsidian itself.** It was tested on Linux, with the page in Chromium.

[PROGRESS.md](PROGRESS.md) lists the parts of each format that could not be confirmed.

## Licence

[MIT](LICENSE). The libraries it contains are listed in
[THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).
