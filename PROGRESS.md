# Progress

Three batches at most. Stop after each one and wait for the user's word.

| Batch | What | State |
|---|---|---|
| 1 | Claude and ChatGPT chats, preview, search, import, undo | done, version 0.1.0 |
| 2 | Facebook messages with people notes in a private area, and photos | not started |
| 3 | guide, final review, version 1.0.0 | not started |

## Rules for this work

- The user's vault is not changed. Results are handed over as ZIP files.
- Hoàng is the only author of every commit. Nothing is pushed or published.
- Only made-up data is in this folder.

## How to build and test

    go test .                               all tests, a few seconds
    go run . -no-window -port 8123 -data DIR   the page at http://127.0.0.1:8123/
    python tools/make_examples.py           writes samples/
    python tools/pack.py OUTPUT.zip         the ZIP with the Windows programs

Needs Go 1.27 or newer. The two libraries are in go.mod. winres/ and the .syso file
hold the icon and program details; go-winres made the .syso file.

## Where things are

| File | What it does |
|---|---|
| scan.go, claude.go, chatgpt.go, docs.go, json.go | find and read exports |
| safe.go | makes chat text harmless inside a vault |
| words.go | secrets, topics |
| plan.go, memo.go, render.go | work out every change; write nothing |
| store.go | import, undo, backup, ZIP |
| app.go, server.go, web/ | the page |

To add a service, write a reader that returns []*Chat (model.go) and call it in
scan.go. Plan, preview, import and undo work on chats from any service.

## Formats that could not be confirmed

No real export was available. These points come from public descriptions that
disagree or are thin:

- Claude: a project id on chats, links between messages for edited branches, and
  the tool calls that make files.
- ChatGPT: the tool calls of canvas documents.

An unknown part of a message is kept as text in the note where it has any, and
counted in the preview.

## Known limits

- Times use the time zone of the computer at the first import, without summer time.
- The first screen reads the whole export into memory. 3,000 made-up chats
  (100 MB) took 7 seconds and 600 MB on a 4-core machine.
- Undo keeps the last five imports.

## Ideas for batch 2

- Facebook exports in JSON store Vietnamese text in a broken encoding that has to
  be repaired.
- Other people's messages go to a private folder of their own that can be left
  out of a shared copy of the vault.
- Photos: read the date from the picture, link by day, do not copy by default.
