"""Root entrypoint re-exporting the FastAPI ``app`` for convenience."""

from app.config import get_settings
from app.main import app

__all__ = ["app"]

if __name__ == "__main__":
    import uvicorn

    cfg = get_settings()
    uvicorn.run("main:app", host=cfg.host, port=cfg.port, reload=False)
