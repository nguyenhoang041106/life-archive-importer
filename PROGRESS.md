# Progress

All three batches are done. Nothing more is planned until the user asks for it.

| Batch | What | State |
|---|---|---|
| 1 | Claude and ChatGPT chats, preview, search, import, undo | done, version 0.1.0 |
| 2 | Facebook messages with people notes in a private area, and photos | done, version 0.2.0 |
| 3 | guide, final review, version 1.0.0 | done, version 1.0.0 |

## Rules for this work

- The user's vault is not changed. Results are handed over as ZIP files.
- Hoàng is the only author of every commit. Nothing is pushed or published.
- Only made-up data is in this folder.

## How to build and test

    go test .                               all tests, a few seconds
    go run . -no-window -port 8123 -data DIR   the page at http://127.0.0.1:8123/
    python tools/make_examples.py           writes samples/
    python tools/pack.py OUTPUT.zip         the ZIP with the Windows programs and Guide.html
    node tools/guide_pictures.mjs           takes the pictures for the guide (see its first lines)

Needs Go 1.27 or newer. The two libraries are in go.mod. winres/ and the .syso file
hold the icon and program details; go-winres made the .syso file.

## Where things are

| File | What it does |
|---|---|
| scan.go, claude.go, chatgpt.go, docs.go, json.go | find and read exports |
| safe.go | makes chat text harmless inside a vault |
| words.go | secrets, topics |
| facebook.go | Messenger and Facebook posts, repairs the text |
| photos.go | photos: dates, exact copies, the note of a month |
| private.go | everything that goes into Private |
| plan.go, memo.go, render.go | work out every change; write nothing |
| store.go | import, undo, backup, ZIP |
| app.go, server.go, web/ | the page |
| docs/guide.html, docs/pictures/ | the guide; pack.py puts the pictures into it |
| during_test.go, damaged_test.go, slow_test.go | notes saved during an import, spoiled exports, odd long lines |

To add a service, write a reader that returns []*Chat (model.go) and call it in
scan.go. Plan, preview, import and undo work on chats from any service.

## Formats that could not be confirmed

No real export was available. These points come from public descriptions that
disagree or are thin:

- Claude: a project id on chats, links between messages for edited branches, and
  the tool calls that make files.
- ChatGPT: the tool calls of canvas documents.
- Facebook, usual export: the exact folder names (they changed several times, so
  they are matched loosely), the older profile layout, call fields other than
  call_duration, the flags for unsent and blocked messages, the names of the
  fields with the picture's date, and whether the parts of a split export repeat files.
- Messenger, encrypted chats: the values of "type", how a group looks, and the
  file names of chats with equal names.
- Known well from several sources: text stored byte by byte and repaired by
  "mend", newest message first, message_N.json parts, photos next to them.

An unknown part of a message is kept as text in the note where it has any, and
counted in the preview.

## Known limits

- Times use the time zone of the computer at the first import, without summer time.
- The first screen reads the whole export into memory. 3,000 made-up chats
  (100 MB) took 7 seconds and 600 MB on a 4-core machine.
- Undo keeps the last five imports.
- 350,000 made-up messages (220 MB ZIP) took 7 seconds to read and 1.3 GB of
  memory. 12,000 photos took under a second, and 2 seconds to copy.
- Photos are compared by contents only. Two sizes of one picture count as two.

## Tested for version 1.0.0

- Go tests, also with the race check; Windows build and vet from Linux.
- Thousands of spoiled exports and ZIPs, and 200,000 damaged picture headers: no
  crash, no unsafe name, exact undo.
- Every screen in Chromium, light, dark and narrow, with made-up exports. The guide too.
- Import into a made-up vault with backup, then undo: the vault was as before.
- Archives of 0.1.0 and 0.2.0 taken further by 1.0.0, then undone.
- Vault test lab 0.2.0 and 1.0.0, all situations, several seeds: no damage. Notes
  saved by hand while an import ran were all kept. It marks two things as "Look", both
  expected: after a stop half way there are unfinished files until undo is pressed,
  and notes you wrote in stay after undo although notes they link to are gone.
- Not tested: real exports, Windows, Obsidian.

## If work goes on

- Look first at whatever a try with a real export or on Windows brings up.
