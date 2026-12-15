"""Regenerate the bundled synthetic CSV templates from a fixed seed."""
import csv
from datetime import datetime, timedelta
import math
from pathlib import Path
import random
import statistics

ROOT = Path(__file__).resolve().parent.parent
FIELDS = ("VO2(3)", "VCO2(3)", "RER", "H(3)", "XT+YT", "Feed", "Drink", "Weight", "TempC")
UNITS = ("[ml/h]", "[ml/h]", "", "[kcal/h]", "[Cnt]", "[g]", "[ml]", "[g]", "[C]")
WINDOW = 48 * 3600
CUT = 24 * 3600
RESUME = CUT + 30 * 60


def perturb_measurements(batches, mass, rng):
    def sem(values):
        return statistics.stdev(values) / math.sqrt(len(values)) if len(values) > 1 else 0.0

    def perturb(value, bound):
        if value is None:
            return ""
        # Keep nonnegative measurements nonnegative before rounding.
        lower = max(-bound, -value) if value >= 0 else -bound
        shifted = value + rng.uniform(lower, bound)
        assert abs(shifted - value) <= bound + 1e-12
        result = f"{shifted:.2f}"
        assert abs(float(result) - value) <= bound + 0.005 + 1e-12
        return "0.00" if result == "-0.00" else result

    bounds = [
        sem([values[column] for rows in batches for _, _, values in rows if values[column] is not None])
        for column in range(len(FIELDS))
    ]
    mass_bound = sem(list(mass.values()))
    perturbed_mass = {animal: perturb(value, mass_bound) for animal, value in mass.items()}
    perturbed_batches = [
        [(at, sample, tuple(perturb(value, bound) for value, bound in zip(values, bounds)))
         for at, sample, values in rows]
        for rows in batches
    ]
    return perturbed_batches, perturbed_mass


def synthetic_data():
    rng = random.Random(3101)
    batches = []
    mass = {}
    for batch in range(2):
        rows = []
        for subject in range(1, 5):
            key = f"EX{batch * 4 + subject:03}"
            weight = round(22 + subject * 0.7 + batch + rng.random(), 3)
            mass[key] = weight
            for minute in range(0, 48 * 60 + 1, 10):
                phase = math.sin(minute * math.tau / 1440)
                vo2 = 105 + subject * 4 + 9 * phase + rng.uniform(-4, 4)
                rer = .8 + .04 * phase + rng.uniform(-.015, .015)
                values = vo2, vo2 * rer, rer, vo2 * .0045, 6 + phase * 2, .025 + phase * .009, .028, weight, 36.5
                rows.append((minute * 60, key, tuple(round(value, 6) for value in values)))
        batches.append(rows)
    return perturb_measurements(batches, mass, rng)


def write_template(directory, name, samples, mass, date, source_note):
    subjects = sorted({sample for _, sample, _ in samples})
    identities = {sample: (box, (box - 1) % 2) for box, sample in enumerate(subjects, 1)}
    with (directory / name).open("w", encoding="utf-8-sig", newline="") as output:
        writer = csv.writer(output, lineterminator="\n")
        writer.writerows([
            ["TSE TimePlot CSV template", source_note],
            ["Export_Date_Order", "YMD"],
            ["Export_Intake_Modes", "feed", "interval", "drink", "interval"],
            ["TSE TimePlot group names", "Example A", "Example B"],
            ["Box", "Animal No.", "Weight [g]", "Group", "Group.Code"],
        ])
        for sample, (box, group) in identities.items():
            writer.writerow([box, sample, mass[sample], ("Example A", "Example B")[group], group])
        writer.writerows([[], ["Date", "Time", "Animal No.", "Box", *FIELDS, "Group"],
                          ["", "", "", "", *UNITS, ""]])
        for elapsed, sample, values in sorted(samples, key=lambda row: (row[1], row[0])):
            at = date + timedelta(seconds=elapsed)
            box, group = identities[sample]
            writer.writerow([at.date().isoformat(), at.strftime("%H:%M:%S"), sample, box, *values, group])
    return identities


def make_templates(directory, batches, mass, source_note):
    directory.mkdir(parents=True, exist_ok=True)
    first, second = batches
    for name in ("TimePlots_48h_Template.csv", "CropRuns_48h_Template.csv"):
        write_template(directory, name, first + second, mass, datetime(2030, 1, 1, 8), source_note)
    for number, rows in enumerate(batches, 1):
        write_template(directory, f"CombineRuns_Run{number}.csv", rows, mass, datetime(2030, 2, number * 7 - 6, 8), source_note)

    early = [row for row in first if row[0] <= CUT]
    later = [row for row in first if row[0] >= RESUME]
    # Keep an exact 30-minute gap even if the source clocks drift slightly.
    delta = min(row[0] for row in later) - max(row[0] for row in early) - 30 * 60
    later = [(at - delta, subject, values) for at, subject, values in later]
    origin = datetime(2030, 3, 1, 8)
    first_ids = write_template(directory, "ContinuousRuns_Part1.csv", early, mass, origin, source_note)
    second_ids = write_template(directory, "ContinuousRuns_Part2.csv", later, mass, origin, source_note)
    assert first_ids == second_ids


if __name__ == "__main__":
    make_templates(ROOT / "cmd/tse-timeplot/assets/templates", *synthetic_data(), "Synthetic training data")
