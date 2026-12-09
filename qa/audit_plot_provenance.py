"""Inspect native-rendered vector output from the synthetic HTTP checks.

Usage: python qa/audit_plot_provenance.py QA_DIR
Optional developer dependency: PyMuPDF. The application does not use it.
"""
import collections
import json
import re
import sys
import xml.etree.ElementTree as ET
import zipfile
from pathlib import Path

import fitz

AI_LABEL = re.compile(
    r"\b(?:openai|chatgpt|codex|dall[ -]?e|midjourney|stable diffusion|adobe firefly|"
    r"c2pa|content credentials|AI[- ](?:generated|created|assisted)|"
    r"(?:generated|created) (?:by|with) (?:generative )?AI)\b|"
    r"(?:由\s*)?(?:人工智能|AI)\s*(?:生成|绘制|制作)", re.IGNORECASE,
)
SYNTHETIC_DIRS = ("time_http", "shared_http", "combine_http", "crop_http", "processing_export", "processing_v15")


def drawings(root):
    for directory in SYNTHETIC_DIRS:
        for path in sorted((root / directory).rglob("*")):
            label = path.relative_to(root).as_posix()
            suffix = path.suffix.lower()
            if suffix in (".svg", ".pdf"):
                yield label, suffix, path.read_bytes()
            elif suffix == ".zip":
                with zipfile.ZipFile(path) as archive:
                    for name in sorted(archive.namelist()):
                        extension = Path(name).suffix.lower()
                        if extension in (".svg", ".pdf"):
                            yield label + "!" + name, extension, archive.read(name)


def inspect_svg(data):
    root = ET.fromstring(data)
    if root.tag != "{http://www.w3.org/2000/svg}svg":
        raise ValueError("invalid SVG root")
    if any(node.tag.rsplit("}", 1)[-1] in ("image", "foreignObject", "script") for node in root.iter()):
        raise ValueError("non-vector or active SVG content")
    # The full document includes visible text, comments, attributes and metadata.
    return data.decode("utf-8") + "\n" + "\n".join(root.itertext()), set(), set(), False


def inspect_pdf(data):
    with fitz.open(stream=data, filetype="pdf") as doc:
        if not len(doc) or any(p.get_image_info() for p in doc):
            raise ValueError("empty PDF or raster image content")
        metadata = doc.metadata or {}
        text = list(str(v) for v in metadata.values())
        xmp = doc.get_xml_metadata()
        text.append(xmp or "")
        fonts = set()
        font_refs = set()
        for page in doc:
            text.append(page.get_text())
            font_refs.update(font[0] for font in page.get_fonts())
            text.extend(str(link.get("uri", "")) for link in page.get_links())
            for annot in page.annots() or ():
                text.extend(str(value) for value in annot.info.values())
        for ref in font_refs:
            name, _, _, embedded = doc.extract_font(ref)
            fonts.add(fitz.Font(fontbuffer=embedded).name if embedded else name)
        text.extend(fonts)
        text.extend(doc.xref_object(i) for i in range(1, doc.xref_length()))
        return "\n".join(text), {metadata.get("producer", "")}, fonts, bool(xmp)


def verify_coverage(paths):
    expected = set()
    for metric in ("vo2", "vco2", "rer", "ee", "feed", "drink"):
        for ext in ("svg", "pdf"):
            expected.add(f"time_http/timeplots_analysis.zip!timeplots/{metric}/timeplot.{ext}")
            expected.add(f"time_http/box_all_summary.zip!boxplots/{metric}.{ext}")
            expected.add(f"time_http/box_all_daily.zip!boxplots/{metric}_day01.{ext}")
    for graph in ("energy_vs_mass", "mass_trace", "cumulative_energy"):
        for ext in ("svg", "pdf"):
            expected.add(f"time_http/qc_all_plots.zip!plots/{graph}.{ext}")
    expected.update((
        "combine_http/prepared_runs.zip!combined_ranges_before.svg",
        "combine_http/prepared_runs.zip!combined_ranges_after.svg",
        "combine_http/split_runs.zip!split_01_ranges_before.svg",
        "combine_http/split_runs.zip!split_01_ranges_after.svg",
        "crop_http/cropped_runs.zip!original_ranges.svg",
        "crop_http/cropped_runs.zip!cropped_ranges.svg",
        "crop_http/cropped_runs.zip!analysis_ranges.svg",
        "processing_v15/continuous_short.zip!original_ranges.svg",
        "processing_v15/continuous_short.zip!continuous_ranges.svg",
        "processing_v15/continuous_long.svg",
    ))
    if missing := expected.difference(paths):
        raise SystemExit("Missing plot coverage:\n" + "\n".join(sorted(missing)))
    return len(expected)


def main(root):
    failures = []
    counts = collections.Counter()
    inspected, producers, fonts, xmp = [], set(), set(), []
    for name, suffix, data in drawings(root):
        counts[suffix[1:]] += 1
        inspected.append(name)
        try:
            content, producer, plot_fonts, has_xmp = (inspect_svg if suffix == ".svg" else inspect_pdf)(data)
            producers.update(producer)
            fonts.update(plot_fonts)
            if has_xmp:
                xmp.append(name)
            if match := AI_LABEL.search(content):
                failures.append({"file": name, "marker": match.group(0)})
        except (ValueError, ET.ParseError, RuntimeError) as error:
            failures.append({"file": name, "error": str(error)})
    required = verify_coverage(inspected)
    result = {"inspected_files": dict(counts), "required_outputs": required,
              "pdf_producers": sorted(producers), "pdf_fonts": sorted(fonts),
              "pdf_with_xmp": xmp, "findings": failures, "passed": not failures,
              "inspected_paths": inspected}
    (root / "plot_provenance_audit.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    if failures:
        raise SystemExit(json.dumps(failures, ensure_ascii=False))
    print(f"PASS: inspected {counts['svg']} SVG and {counts['pdf']} PDF files, including {required} required outputs")


if __name__ == "__main__":
    main(Path(sys.argv[1]))
