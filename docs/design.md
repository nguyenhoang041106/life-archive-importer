# Design

## What it is for

Old chats hold decisions, explanations and dates that are hard to find again.
This tool turns the export files of chat services into dated, linked markdown
notes for an Obsidian vault. It works by fixed rules, offline, and has to
still work years from now with nothing else installed.

## Rules it must never break

1. An export file is only ever read.
2. By default the vault is not touched: the notes go to a folder of the program
   and into a ZIP. Nothing is written before a preview was shown and accepted.
3. Writing straight into the vault is a choice. It backs up the whole vault first
   and writes only inside the archive's own folder.
4. A note that was edited, moved or deleted by hand is left as it is.
5. The last import can be undone, also after a crash half way.
6. Whatever is not understood or left out is counted and shown, not dropped silently.
7. No network, except a page served to this computer.

## Ways it could have been built

| Way | For | Against |
|---|---|---|
| **One Windows program with a local page (chosen)** | nothing to install, fast on large exports, a real preview | unsigned, so Windows warns once |
| Python scripts | easy to change | needs Python on the PC, no good preview |
| An Obsidian plugin | lives where the notes are | breaks with Obsidian's updates, can touch the whole vault |

## What lands in the vault

    Life archive/
      Life archive home.md            months, topics, last import
      Months/Archive 2026-12.md       every chat of the month by day; very short chats in full
      Topics/Archive topic Music.md   chats on that topic, newest first
      Chats/2026-12/2026-12-29 Title.md
      .importer/                      what was imported, and copies for undo

- One note per chat, not per message. Chats under 600 characters stay inside
  the month note, so that small talk does not fill the vault.
- Names are unique in the whole vault, and links use only the name, so notes can
  be moved to another folder.
- Everything below the marker line at the end of a note belongs to the reader and
  survives later imports.
- Text from a chat must not act on the vault. Links, tags, tasks, comments, HTML,
  images from the internet and query blocks inside chats are turned into plain text.

## The program's own folders

They lie next to the program: `Put exports here`, `Made-up examples`, `Output`
(with `Example` for the examples), `Settings` and `Backups`. When the program runs
from inside a ZIP or its folder cannot be written, it uses
`Documents\Life Archive Importer` instead.

`Output/Life archive` is also the memory of what was imported, so it stays. An
archive that was unzipped into the vault carries the same record with it, and
"Straight into my vault" goes on from there.

## Several exports of the same account

A later export holds the older chats again. A chat is recognised by its service
and id. The newest copy wins, a chat missing from the newer export stays, and only
notes whose text changed are written again.

## Batches

1. Claude and ChatGPT chats, preview, import, undo.
2. Facebook messages (in a private area, with a note per person) and photos.
3. Guide, final review, version 1.0.0.
