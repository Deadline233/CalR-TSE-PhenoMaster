"""Public CI checks using synthetic data, including a compiled local server."""
from check_common import options, run_checks

if __name__ == "__main__":
    run_checks(options(__doc__))
