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

## L2 — the proof could not fail

Stage 1.2 ended with a script that takes each part away under load and prints what happened. It ran the load in the
background and dropped its result, so it went on and ended well whatever the report said. The author read the output by
eye and was satisfied, because in every trial nothing had been lost. The review replaced Docker with a stub that reported
777 lost positions: exit 0.

## L3 — the limit was tested on the part, not on the whole

"A processor asked to stop ends in under 10 s, also with the database frozen" had a test, of the function that saves a
batch. The process also says goodbye to the database, and that took 65 seconds; it also asks the broker to let it go, and
with the broker frozen that took 17. Each was found by stopping the real container with one dependency paused.

## L4 — a protection was turned off inside a fix

The review of Stage 1.2 showed good positions reaching the dead letter queue after 21 lost connections. The fix turned the
limit of deliveries off, with a comment, a test and an ADR that quoted the warning of the documentation, and called itself
closed. Everything was written down except that it was a choice for somebody else. Looked at again as a choice, it was
the wrong one: the processor can say that the fault is not of the message, and then the limit may stay.

## L5 — four times is not never

Each kind of death had been tried once or twice under load, and the document said "nothing confirmed is missing". The
database was killed four times without loss before the fifth lost a batch. Taken apart, the loss happened in about half of
the rounds of a program that writes without pause, and much less often in the system, which rests between batches. A single
round could not have told the two apart.

## L6 — busy looked like dead

The review showed that a hung broker stopped the receiver for good, and the fix gave each write three seconds. The test had a
broker that never came back, and passed. Under load, a broker emptying a long queue also stops reading, and the receiver
dropped four good connections in two minutes. The case that was missing was the ordinary one.

## L7 — it stopped happening, and nobody knew why

With MongoDB as a set nothing was lost in 44 rounds, and the document said "the cause is not known here" as if that were an
end. Looking for the cause took an hour and changed three things. The defect was not of a version nor of chance: it was what
the request meant to a database that runs alone. There were two correct ways out and not one, so there was a choice to make.
And the speed that the set seemed to cost was speed that had never been real. It also gave a test that takes a second, where
the only one before was to kill the database dozens of times.

## L8 — the database was changed to suit a wrong request

The line of the first commit asked for the majority of the servers, with a comment saying that this waits for the disk. When it
turned out not to, on a database that runs alone, the database became a replica set of one: a service to declare it, a check
at the start, special addresses. It worked, and from then on the question was how to improve the set and not whether it was
needed. Even after the cause was known, two solutions were compared and both kept naming a number of servers. Going back to
the line and asking what it had meant to say gave the answer: only the disk. 74 lines went out and 10 came in, and it holds in
every arrangement that was tried, where each of the other two failed in one.

## L9 — the first correction that worked was recommended

The index of the history was slow, a period of ten minutes in front of it gave seven times the speed in forty seconds, and that
went into the plan. A longer run had already shown the speed falling by half, and the plan called the reason "likely". Looking
for it showed that the vehicles were being sent in the order of their names. Sent mixed, the correction fell from 45,000 to
3,000 a second in three minutes. The period was too long: the part of the index in use grew until it did not fit in memory.
The same search asked what the index was for, and found that the identity of the position could do its work.

## L10 — the minute was written twice

The identity proposed was minute, vehicle and time, and the time already has the minute. The repetition did no harm that showed,
so nobody asked what it was for. Writing one real record would have shown it.

The correction then made a mistake of its own. The option without the minute had been put aside with a reckoning: to read an
hour of one vehicle it passes by 36 million records and uses 720. That was right and enough. It was measured all the same, and
went into the table of the options, where somebody had to spend time on it. A reckoning that rules out by a wide margin ends
the matter in one line. Measuring is for what it does not settle, and there it was useful: it showed that the advantage in disk of
keeping many positions in one record came from every position having the same coordinates, and that the speed of the present
way goes from 843 to 10,396 with the state of the disk.
