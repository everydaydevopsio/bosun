"""Shared inclusive-start, exclusive-end UTC window for local Bosun state."""

from datetime import datetime, timezone
import re


_FRACTION = re.compile(r"(\.\d{1,9})(?=Z$|[+-]\d{2}:\d{2}$)")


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
        # Go emits RFC3339Nano; older Python accepts at most six digits.
        normalized = _FRACTION.sub(lambda match: match.group(1)[:7], value)
        parsed = datetime.fromisoformat(normalized.replace("Z", "+00:00"))
    except ValueError:
        return None
    return parsed.astimezone(timezone.utc) if parsed.tzinfo is not None else None
