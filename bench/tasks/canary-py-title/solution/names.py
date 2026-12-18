def display_name(first, last):
    """Return "Last, First" with surrounding whitespace removed. Callers depend
    on the names keeping their original capitalisation (e.g. "McDonald")."""
    return last.strip() + ", " + first.strip()
