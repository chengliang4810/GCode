"""List repository text candidates and their working-tree byte sizes as CSV."""

import csv
import os
from pathlib import Path
import subprocess
import sys


def category(path):
    parts = path.parts
    name = path.name.lower()
    if name in {'agents.md', 'agents.override.md', 'claude.md', 'gemini.md'}:
        return 'instructions'
    if name == '.cursorrules' or '.cursor' in parts and 'rules' in parts or path.suffix == '.mdc':
        return 'rules'
    if parts[0] == '.agents' or 'skills' in parts and name == 'skill.md':
        return 'skill-entry' if name == 'skill.md' else 'skill-support'
    if path.suffix.lower() == '.md':
        return 'markdown-candidate'
    return None


def main():
    root = Path(os.fsdecode(subprocess.check_output(['git', 'rev-parse', '--show-toplevel']).rstrip(b'\r\n')))
    paths = subprocess.check_output(
        ['git', 'ls-files', '-z', '--cached', '--others', '--exclude-standard'], cwd=root
    )
    writer = csv.writer(sys.stdout, lineterminator='\n')
    writer.writerow(['path', 'bytes', 'kind', 'origin'])
    for entry in sorted(set(paths.split(b'\0')) - {b''}):
        relative = Path(os.fsdecode(entry))
        kind = category(relative)
        path = root / relative
        if kind and path.is_file():
            origin = 'third-party-or-reference' if relative.parts[0] in {'third_party', 'reference'} else 'project'
            writer.writerow([relative.as_posix(), path.stat().st_size, kind, origin])


if __name__ == '__main__':
    main()
