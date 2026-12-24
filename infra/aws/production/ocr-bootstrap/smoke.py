"""Exercise the real worker with a synthetic single-page licence fixture."""
import base64
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys


def fixture():
    content = b"BT /F1 28 Tf 60 350 Td (Food licence number 12345678) Tj ET"
    objects = [
        b"<< /Type /Catalog /Pages 2 0 R >>",
        b"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
        b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 600] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
        b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
        b"<< /Length %d >>\nstream\n%s\nendstream" % (len(content), content),
    ]
    pdf = b"%PDF-1.4\n"
    entries = b"0000000000 65535 f \n"
    for i, obj in enumerate(objects, 1):
        entries += b"%010d 00000 n \n" % len(pdf)
        pdf += b"%d 0 obj\n%s\nendobj\n" % (i, obj)
    return pdf + b"xref\n0 6\n" + entries + b"trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n" % len(pdf)


def png():
    return subprocess.check_output(["pdftoppm", "-singlefile", "-scale-to", "1200", "-png", "-"],
                                   input=fixture())


def invoke(data, mime):
    out = Path(os.environ["RUNNER_TEMP"]) / "result.json"
    event = dict(data=base64.b64encode(data).decode(), mime=mime,
                 source="auto", owner=secrets.token_hex(32))
    subprocess.run(["aws", "lambda", "invoke", "--function-name", "fe3dr-production-document-ocr",
                    "--cli-binary-format", "raw-in-base64-out", "--payload", json.dumps(event),
                    str(out)], check=True, stdout=subprocess.DEVNULL)
    result = json.loads(out.read_bytes())
    return result


def check(data, mime):
    result = invoke(data, mime)
    if result.get("status") == "timeout":
        print("Worker timed out on first attempt for", mime)
        result = invoke(data, mime)
    if result.get("status") != "completed" or result.get("cached") is not False:
        raise SystemExit("Worker did not return a confident uncached result")
    if not any("12345678" in item["text"] for page in result["document"]["pages"]
               for item in page["observations"] if item["level"] == "line"):
        raise SystemExit("Missing synthetic document number")
    print("Fe3dr private OCR synthetic document passed", mime)


if __name__ == "__main__":
    check(fixture(), "application/pdf")
    if "--images" in sys.argv:
        check(png(), "image/png")
        check(fixture(), "application/pdf")
