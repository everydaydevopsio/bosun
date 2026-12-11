"""Validate private evaluation output paths before writing sensitive rows."""

from pathlib import Path


def is_worktree_marker(path):
    if path.is_file():
        return path.read_text(errors="replace").startswith("gitdir:")
    return path.is_dir() and (path / "HEAD").is_file()


def private_dir(path):
    """Create an absolute private directory outside every Git worktree."""
    if not path.is_absolute() or path == Path("/"):
        raise ValueError("private output must use an absolute directory other than root")
    resolved = path.resolve()
    if any(is_worktree_marker(parent / ".git") for parent in (resolved, *resolved.parents)):
        raise ValueError("private output must be outside a Git worktree")
    path.mkdir(mode=0o700, parents=True, exist_ok=True)
    if path.is_symlink() or not path.is_dir() or path.stat().st_mode & 0o077:
        raise ValueError("private output directory must have mode 0700")
    return path


def private_file_parent(path):
    if not path.is_absolute() or path == Path("/"):
        raise ValueError("private output file must use an absolute path")
    private_dir(path.parent)
