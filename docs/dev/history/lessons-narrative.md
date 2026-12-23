# Lessons learned — the complete narrative

> ## This file is HISTORY. The working list is [`../lessons-learned.md`](../lessons-learned.md).
>
> Each lesson here carries the concrete case, how it was discovered, the reasoning that was wrong,
> and the dated tightenings of its check — ten to twenty lines of prose per row.
>
> It is separate because it has **two readers with opposite needs**. Whoever starts a phase needs
> the rows of their phase in seconds, and for that the prose is an obstacle. Whoever wants to
> understand **why** a check has the shape it has needs the whole case, and summarising it would
> destroy the value.
>
> So: the short list is the instrument, and this file is the source of the why. A lesson keeps the
> same number in both places, and this file is **append-only**.
>
> ⚠️ **A row there without its narrative here is allowed, and is DEBT** — not a broken promise. The
> short row is written in the turn the error is discovered, when the narrative is ten to twenty
> lines nobody has yet; demanding both at once is how a lesson ends up recorded nowhere. What is
> not allowed is the gap going unnoticed: recount both with
> `grep -oE '^\| L[0-9]+' <file> | sort -u | wc -l`, and list the outstanding ones with `comm -23`
> over the two lists of numbers. A repository whose narrative file does not exist yet owes every
> row of it.

---

| # | Date | Phase | The case, in full | How it was found | The check, and its tightenings | Where it lives |
|---|---|---|---|---|---|---|

## L1 — a rule was LIVE, and its test passed with the rule broken

Stage 1.1 was built and its rules written by the same agent, on the same day. "`202` only after the broker confirms"
cited a test of the HTTP handler with a fake queue that always said yes. The clean-context review removed the wait for
the confirmation, and the suite stayed green. The same review found a race in the last position that the shuffled test
passed 40 times out of 40. Both rules read as proven. The check asks the one question neither rereading nor a green
suite answers: does the test fail when the line is wrong?
