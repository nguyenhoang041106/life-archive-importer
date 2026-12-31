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

## Facebook messages, people and photos

Ways to keep other people's messages apart:

| Way | For | Against |
|---|---|---|
| **One folder `Private` inside the archive (chosen)** | one import, one undo, one folder to leave out when sharing | the rest must never name what is in it |
| A second archive next to the first | fully apart | two records, two undos, and links between them break easily |
| A tag on each private note | simple | a copied folder takes everything along |

    Life archive/Private/
      Private home.md                       people, groups, months
      Months/Private 2026-12.md             who and how much on each day, photos
      People/Lan Phạm.md                    first and last message, months, groups, short months in full
      Groups/Hội bạn cấp 3.md               the same for a group
      Messages/Lan Phạm/2026-12 Lan Phạm.md the messages of one month
      Topics/Private topic Music.md         months of messages on that topic
      Photos/Photos 2026-12.md              photos and videos by day

- Notes outside `Private` say only "there is a private note for this month".
  They never hold a name, a title or a number from inside it.
- A person's name in the archive is the one the export gives. Two people with the
  same name get two notes when the export has two numbers for them.
- Facebook has two downloads: the usual export, and the encrypted chats from
  Messenger's own settings. Both may hold the same messages. They are joined by
  the number of the conversation, or by the names in it, and a message with the
  same sender, time and text is kept once.
- A month of messages is replaced only by a copy that covers at least as much.
  An export of a shorter period therefore never makes the archive poorer.
- Photos are not moved, changed or deleted. The notes link to where they are. As a
  choice they are copied into `Private/Photos`, so that they show inside the notes.
- The date of a photo comes from Facebook's own record, the picture itself or
  the file name, in that order of trust for each kind. Without any of them it is
  listed as undated. The date of the file is not used, because a download changes it.
- Exact copies are found by their contents and listed once.
- "A copy to share" is a ZIP without `Private` and without the hidden record,
  which knows names too.

## The program's own folders

They lie next to the program: `Put exports here`, `Made-up examples`, `Output`
(with `Example` for the examples), `Settings` and `Backups`. When the program runs
from inside a ZIP or its folder cannot be written, it uses
`Documents\Life Archive Importer` instead.

`Output/Life archive` is also the memory of what was imported, so it stays. An
archive that was unzipped into the vault carries the same record with it, and
"Straight into my vault" goes on from there.

## Notes that are saved while an import runs

Obsidian or a sync program may save a note at the moment the import replaces it.
So each note is compared with the preview once more right before it is replaced. Its
old file also stays reachable in the undo folder until the import is done, and is
compared again at the end, because an editor that had it open may still have
written to it. If anything changed, the import stops, everything it did is taken
back, and the change is kept.

An import that was cut off, for example by a power cut, has to be undone before the
next preview.

## Several exports of the same account

A later export holds the older chats again. A chat is recognised by its service
and id. The newest copy wins, a chat missing from the newer export stays, and only
notes whose text changed are written again.

## Batches (all done)

1. Claude and ChatGPT chats, preview, import, undo.
2. Facebook messages (in a private area, with a note per person) and photos.
3. Guide, final review, version 1.0.0.
