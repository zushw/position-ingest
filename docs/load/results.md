# The target, measured

10,000 positions a second for ten minutes, one per packet, with a database that is already full, and reads at the same time.
Measured on 2026-12-24 with `sh load/measure.sh`, code of commit `9be2aee`. Every confirmed position is looked up in the
database, one by one.

**The computer:** Intel i5-12450HX (12 logical cores), 32 GB, one NVMe disk, Windows 11; Docker with 4 cores and 4 GB, and
nothing else heavy running. The load generator runs inside the same Docker and takes its share. Simulated data.

**The case:** the same 50,000 vehicles in every run, each with a past, sending in a mixed order, one position every 5 s.
51 million positions stored at the start of the first run, 78 million at the end of the last. 2,048 connections.

## Ten minutes at 10,000 a second, three times

| | Wanted | Run 1 | Run 2 | Run 3 |
|---|---|---|---|---|
| Accepted, of 6,000,000 | 99% | 100% | 100% | 100% |
| Confirmed and missing | 0 | **0** | **0** | **0** |
| From arrival to disk, 99% under | 1 s | 0.65 s | 0.65 s | 0.65 s |
| Answer to the device, 99% under | — | 269 ms | 228 ms | 231 ms |
| Longest queue | not growing | 5,355 | 3,471 | 2,504 |
| Last position of a vehicle, 99% under (10 a second) | 50 ms | 46 ms | 46 ms | **53 ms** |
| One hour of a vehicle, 720 positions, 99% under (10 a second) | 1 s | 338 ms | 346 ms | 326 ms |
| Memory of the receiver and of the processor | 256 MB | 108, 10 MB | 84, 12 MB | 84, 11 MB |

- **The rate does not fall along the run**, which is what the previous index did.
- **The last position is at the edge of what was wanted**, and one run of the three went over it. Half of them take 5 ms. With
  the generator, the five programs were using some 3.3 of the 4 cores; that the slow ones wait for a core is likely, and was not
  proven. **Stage 1.5** saw it within 26 to 38 ms with the computer free and the disk quick, and at 160 to 212 ms beside programs that take a core or two
  ([`profile.md`](profile.md)).
- The times to disk come from ranges, and are the upper end of the one the value falls in.

The charts are of run 3, the middle one by the answer to the device.

### Positions accepted a second

```mermaid
%%{init: {"themeVariables": {"xyChart": {"plotColorPalette": "#2f81f7"}}}}%%
xychart-beta
    title "Positions accepted a second"
    x-axis "seconds since the start" 10 --> 600
    y-axis "positions a second" 0 --> 11171
    line [9970, 10010, 9997, 9966, 9917, 10104, 9964, 10020, 10026, 9983, 9971, 10040, 9965, 9881, 10151, 9922, 10069, 10006, 9830, 10082, 10101, 9990, 9950, 9991, 10069, 9953, 10045, 9949, 10037, 9987, 9981, 10047, 9894, 10043, 10046, 10025, 9972, 9987, 10020, 10012, 9991, 9993, 9997, 10007, 9988, 9851, 10155, 10024, 9989, 9928, 10017, 10068, 9934, 10022, 10003, 10039, 9813, 10152, 10016, 9998]
```

### Delay from arrival to disk, 99% under

```mermaid
%%{init: {"themeVariables": {"xyChart": {"plotColorPalette": "#2f81f7"}}}}%%
xychart-beta
    title "Delay from arrival to disk, 99% under"
    x-axis "seconds since the start" 10 --> 600
    y-axis "seconds" 0 --> 2
    line [0.265, 0.414, 0.414, 0.414, 0.414, 0.414, 0.517, 0.517, 0.414, 0.517, 0.517, 0.517, 0.646, 0.517, 0.517, 0.517, 0.414, 0.517, 0.646, 0.646, 0.646, 0.414, 0.646, 0.517, 0.517, 0.414, 0.646, 0.646, 0.517, 0.646, 0.808, 0.414, 0.517, 0.646, 0.517, 0.517, 0.331, 0.517, 0.517, 0.414, 0.517, 0.517, 0.414, 0.517, 0.808, 0.517, 0.517, 0.646, 0.646, 0.808, 0.517, 0.331, 0.646, 0.646, 0.517, 0.646, 0.517, 1.01, 0.517, 0.517]
```

### Messages waiting in the queue, at most

```mermaid
%%{init: {"themeVariables": {"xyChart": {"plotColorPalette": "#2f81f7"}}}}%%
xychart-beta
    title "Messages waiting in the queue, at most"
    x-axis "seconds since the start" 10 --> 600
    y-axis "messages" 0 --> 2755
    line [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 478, 0, 0, 0, 445, 0, 518, 0, 0, 0, 0, 0, 295, 139, 249, 487, 1551, 0, 0, 676, 213, 0, 0, 0, 0, 0, 0, 54, 0, 0, 1652, 0, 0, 1096, 0, 1018, 142, 0, 660, 852, 0, 575, 120, 2504, 0, 0]
```

**Once more on 2026-12-30, with the code of the end of Stage 1.5** and 209 million positions stored: 6,000,000 accepted, none missing, the last position within 32 ms and
the answer within 228 ms, 99%. It is one run ([`profile.md`](profile.md)).

## How many positions to save at a time

Three runs of each, at 10,000 a second for 20 s (5 s with one at a time, which does not keep up). The middle one is shown.

| Batch of up to | Keeps up | To disk, 99% under | Still to save when the load ends |
|---|---|---|---|
| 1 | no: some 280 a second | — | 3 minutes, for 5 s of load |
| 100 | yes, behind at times | 1.6 s | 1.6 s |
| **500** | yes | 0.33 s | 0.1 s |
| 1,000 | yes | 0.26 s | 0.1 s |

500 and 1,000 are a tie: in both a batch closes by its 50 ms, half of them with 256 packets or fewer. The default stays at 500, which leaves less to
do again when a save fails.

## A minute without the database, three times

| | Run 1 | Run 2 | Run 3 |
|---|---|---|---|
| Away | 74 s | 73 s | 71 s |
| Longest queue | 716,865 | 726,175 | 679,392 |
| Refused with `503`, of 2,050,000 | 39,898 | 40,059 | 30,034 |
| For how long | 4 s | 5 s | 3 s |
| Caught up after, with the load still on | 114 s | 115 s | 120 s |
| Confirmed and missing | **0** | **0** | **0** |

- The refusals are the memory limit of the broker, 850 MiB: its log has the alarm at the second in which they begin, in the three
  runs. Those devices were told to try later. **Corrected in Stage 1.4**: the line that limited the broker's log had no effect, and
  the same minute now refuses nothing ([`queue.md`](queue.md)).
- A read asked meanwhile got `503` in 1.8 s.

## What this does not show

- A run of hours, a computer with the services apart, or a real network.
- A device that sends hours late writes in an old minute, which is not in memory. It is saved right, and slower; how much slower
  was not measured.

## Beside other heavy programs

What the system needs and does not get then is a core. The same light load, 500 positions and 10 hours read a second for 20 s, from a cold
cache, one run of each:

| What else was running | One hour, half under | Refused, of 200 | One read of the disk |
|---|---|---|---|
| nothing | 35 ms | 0 | 1.0 ms |
| a local language model | 454 ms | 0 | 1.2 ms |
| the model, and 36 loops that only take processor | 840 ms | 2 | 1.1 ms |
| the model, and the tests of this repository | 1,598 ms | 180 | 1.2 ms |

The disk was the first suspect, and answered in the same time in all of them. A read is refused when it goes past 1.8 s. Nothing
confirmed was missing in any.

## Again

```bash
docker compose up -d --build --wait
docker compose run --rm fill        # 50 million positions, several minutes
sh load/measure.sh                  # an hour, or one part: sh load/measure.sh target-1
```
