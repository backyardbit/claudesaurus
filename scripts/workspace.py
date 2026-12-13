"""Build the optional Mac workspace separately from the shipped panel."""
from pathlib import Path
import shutil
import subprocess

dist = Path("dist/native")
build = ["swift", "build", "--package-path", "native", "--scratch-path", ".tmp/workspace"]
subprocess.run(build, check=True)
products = Path(subprocess.check_output(build + ["--show-bin-path"], text=True).strip())
binary = dist / "RexWorkspace.new"
shutil.copy2(products / "RexWorkspace", binary)
binary.replace(dist / "RexWorkspace")
