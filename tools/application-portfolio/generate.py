#!/usr/bin/env python3
"""Generate immutable-source Maven SBOMs for the application portfolio."""
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / 'open-source-portfolio'))
import collect

if __name__ == '__main__':
    collect.main(HERE)
