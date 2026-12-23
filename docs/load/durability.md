# Does MongoDB keep what it confirms?

Measured on 2026-12-23, MongoDB 9.0.9, driver for Go 2.11.0, in Docker on the computer described in
[`failures.md`](failures.md).

## How the question came up

Killing the database under load had lost nothing in several runs, and then lost **48 confirmed positions** of 145,000. They
were one batch, sent within 0.04 s of the death. The processor had been told that they were saved, and had told the queue to
forget them.

## The experiment

`sh load/durability.sh` leaves out everything of this system. Four writers insert batches of 50 documents, wait for the
confirmation of each, and write down what was confirmed. The database is killed with `kill -9` in the middle, started again,
and asked for each confirmed document.

| MongoDB | Asked for | Rounds | With loss | Lost of the confirmed |
|---|---|---|---|---|
| alone | majority and journal | 29 | **19** | 7,800 of 893,800 |
| set of one member | majority | 9 | **0** | 0 of 115,750 |

Rounds made by hand before the script, with the same program: alone, 25 with loss in 45; the set, none in 35. What was lost
had always been confirmed in the last instant before the death.

## What is known and what is not

- The [documentation](https://www.mongodb.com/docs/manual/reference/write-concern/) says that a MongoDB that runs alone
  confirms these writes after they are in the journal on disk. That is not what was measured.
- **The cause is not known here.** It may be of this version, of this way of running it, or of something the experiment does
  not control. No other version was compared.
- Zero in 44 rounds is strong evidence and not a proof. With the loss rate of the lone database, 44 rounds without loss would
  not happen by chance.
- A `kill -9` ends the program and not the computer. A power cut was not tested.
