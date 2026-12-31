# 0036 — How the interface and the website look

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked to review the panel and the website against a list of what makes an interface look generated. The details below were decided to do it, and the maintainer approved them directly on 2026-12-30, without a decision issue.

## Context

Each version added its own pages, and they did not agree on everything: the size of a title, how a date is written, or which badge a row has. Many texts said the same as the title above them, and the website had a box and an icon around almost everything.

## Decision

These are the rules of the two of them. A new page follows them.

- **Texts.** A line under a title says something that people get wrong, or it is not there. Facts are apart from each other with space, and never with a dot between them. A button says what it does: “Add the channel”, and not “Add”.
- **Values.** `apps/web/src/lib/format.ts` writes every date, time, size and duration, each kind in one way in each language.
- **Badges.** A badge says what needs attention, or the state that people look for. What is as it should be has no badge, or is a plain text. A color means a state, and never a kind of thing.
- **Sizes.** The panel has five sizes of text, and the website another five. The corners of what is inside are smaller than the ones of what is outside.
- **Titles.** They are in the same place in every page, with buttons next to them or without them.
- **Rows and cards.** When one opens something, all of it does. The menus and the links inside still do their own work.
- **Messages.** What somebody sees happen has no message on the screen. A reader of screens says it.
- **Address.** Filters, searches and the time of a chart are in the address, so a page is the same after loading it again. An email never is.
- **Loading.** What loads has a placeholder with its form. When Docker does not answer, every page says it in the same way.
- **Phones.** The fields have letters of 16 px, because a phone makes the page bigger with smaller ones.

## What stays as it was

- The letters are the ones of the system. The panel is a tool, and it looks as the other programs of each computer.
- The state of a container or a stack always has its badge, because people look for it all day.

## Consequences

- Programs that read the interface, as the end-to-end tests, find other texts. The API does not change.
- The images of the website are the ones of this interface.

## Supersedes / Superseded by

None.
