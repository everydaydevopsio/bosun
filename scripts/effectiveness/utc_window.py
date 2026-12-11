"""Shared inclusive-start, exclusive-end UTC window for local Bosun state."""

from datetime import datetime, timezone


def bounds(start, end):
    lower = datetime.fromisoformat(start).replace(tzinfo=timezone.utc)
    upper = datetime.fromisoformat(end).replace(tzinfo=timezone.utc)
    if lower >= upper:
        raise ValueError("UTC window start must precede end")
    return lower, upper


def includes(started, lower, upper):
    value = instant(started)
    return value is not None and lower <= value < upper


def instant(value):
    if not isinstance(value, str):
        return None
    try:
        parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None
    return parsed.astimezone(timezone.utc) if parsed.tzinfo is not None else None
