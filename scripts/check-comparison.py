"""Independent v1 reader for the six-case public exact-byte release suite."""
import hashlib
import json
import statistics
import sys
from pathlib import Path


def require(condition):
    if not condition:
        raise ValueError("invalid evidence")


def read(path):
    with Path(path).open("rb") as stream:
        raw = stream.read(2097153)
    require(len(raw) <= 2097152)
    return raw


def verify_arm(rows, arm):
    attempts = [pair[arm] for pair in rows.values()]
    failed = [a for a in attempts if a["Result"] != a["Expected"]]
    n = len(attempts)
    passed = n - len(failed)
    amounts = {}
    covered = 0
    for attempt in attempts:
        require(attempt["Status"] == "completed" and not attempt["IsolationViolation"])
        require(attempt["Verdict"] == ("pass" if attempt["Expected"] == attempt["Result"] else "fail"))
        for key in ("Execution", "Verification"):
            charge = attempt[key]
            if charge is not None:
                unit = charge["category"] + "/" + charge["currency"]
                amounts[unit] = amounts.get(unit, 0) + charge["micros"]
        covered += all(attempt[k] is not None for k in ("Execution", "Verification"))
    require(len(amounts) == 1)
    unit, total = next(iter(amounts.items()))

    def timing(items):
        result = {}
        for stage in ("Execution", "Evaluation", "EndToEnd"):
            result[stage+"NS"] = sum(a[stage+"NS"] for a in items)
            result[stage+"Count"] = len(items)
        return result

    return dict(Scheduled=n, Started=n, Completed=n, FirstVerified=passed,
                Verified=passed, Missing=0, Attempts=n, StartFailed=0,
                Failures=len(failed), Timeouts=0, Interrupted=0, Cancelled=0,
                Unevaluable=0, Total=timing(attempts), Unsuccessful=timing(failed),
                Costs={unit: dict(Micros=total, CoveredAttempts=covered,
                                  PerVerified=total/passed if passed and covered == n else None)})


def interval(cases, strata, rule):
    metric = rule["Metric"]
    def value(sample):
        if metric == "latency":
            observed = [c[0] for c in sample if c[0] is not None]
            return statistics.median(observed) if observed else None
        if metric == "reliability":
            return sum(5000*(c[2]-c[1]) for c in sample)/len(sample)
        successes = [sum(c[i] for c in sample) for i in (1, 2)]
        if min(successes) == 0:
            return None
        return sum(c[4] for c in sample)/successes[1] - sum(c[3] for c in sample)/successes[0]

    support = sum(metric != "latency" or c[0] is not None for c in cases)
    result = dict(Estimate=value(cases), Low=None, High=None, Support=support,
                  Limitation="", Finding="inconclusive")
    if result["Estimate"] is None:
        result["Limitation"] = "undefined"
        return result
    if support != len(cases):
        result["Limitation"] = "unpaired"
        return result
    state = 1
    values = []
    for _ in range(10000):
        sample = cases.copy()
        for indices in strata.values():
            n = len(indices)
            for i in indices:
                while True:
                    state = 48271*state % 2147483647
                    if state-1 < 2147483646//n*n:
                        break
                sample[i] = cases[indices[(state-1) % n]]
        estimate = value(sample)
        if estimate is None:
            result["Limitation"] = "undefined_draw"
            return result
        values.append(estimate)
    values.sort()
    result.update(Low=values[249], High=values[9749])
    lo, hi = values[249], values[9749]
    if rule["Direction"] == "higher":
        lo, hi = -hi, -lo
    if values[0] == values[-1]:
        result["Limitation"] = "degenerate"
    elif lo > rule["Margin"]:
        result["Finding"] = "regressed"
    elif hi < -rule["Margin"]:
        result["Finding"] = "improved"
    return result


def verify(path, trust):
    raw = read(path)
    manifest = json.loads(read(trust))
    require(manifest == dict(Version=1, Count=24, SHA256=hashlib.sha256(raw).hexdigest()))
    data = json.loads(raw)
    report = data["Report"]
    require(data["Version"] == report["Version"] == 1)
    require(report["Estimator"] == "paired-strata-v1" and data["Rules"] == report["Rules"])
    pairs, groups = {}, {}
    for row in data["Facts"]:
        require(not row["Warmup"] and len(row["Attempts"]) == 1)
        key = row["Case"], row["Repetition"]
        pair = pairs.setdefault(key, {})
        require(row["Arm"] not in pair)
        pair[row["Arm"]] = row["Attempts"][0]
        require(groups.setdefault(row["Case"], row["Stratum"]) == row["Stratum"])
    require(len(pairs) == 12 and len(groups) == 6)
    arms = ["reference", "candidate"]
    measured = report["Measured"]
    for arm in arms:
        require(verify_arm(pairs, arm) == measured[arm.title()])
    missing = any(a["Verification"] is None for pair in pairs.values() for a in pair.values())
    cases, strata = [], {}
    joint, regression = 0, False
    for case, stratum in groups.items():
        strata.setdefault(stratum, []).append(len(cases))
        delays, successes, costs = [], [0, 0], [0, 0]
        for repetition in (1, 2):
            pair = pairs[case, repetition]
            passed = []
            for i, arm in enumerate(arms):
                a = pair[arm]
                passed.append(a["Expected"] == a["Result"])
                successes[i] += passed[-1]
                costs[i] += sum(a[k]["micros"] for k in ("Execution", "Verification") if a[k])
            regression |= passed[0] and not passed[1]
            if all(passed):
                joint += 1
                delays.append(pair["candidate"]["EndToEndNS"]-pair["reference"]["EndToEndNS"])
        cases.append((statistics.median(delays) if delays else None, *successes, *costs))
    require(measured["JointlyVerified"] == joint and measured["Excluded"] == 12-joint)
    require(report["Exclusions"] == ({"unverified": 12-joint} if joint < 12 else {}))
    calculated = {r["Metric"]: interval(cases, strata, r) for r in data["Rules"]
                  if r["Metric"] != "correctness" and not (missing and r["Metric"] == "cost")}
    require(calculated == report["Intervals"])
    findings = {ci["Finding"] for ci in calculated.values()}
    decision = ("regressed" if regression else "incomplete" if missing else
                "regressed" if "regressed" in findings else
                "improved" if findings == {"improved"} else "inconclusive")
    require(report["Decision"] == decision)
    print("verified", joint, "joint pairs,", decision)


if __name__ == "__main__":
    try:
        verify(*sys.argv[1:])
    except (ValueError, KeyError, TypeError, IndexError, OSError, ArithmeticError):
        sys.exit("comparison verification failed")
