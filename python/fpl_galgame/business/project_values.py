"""Project response values shared by the installed and compatibility sites."""

from fpl_galgame.business.schemas.base import GalgameWorkshopProjectOut
from fpl_galgame.business.storage.models import GalgameWorkshopProject
from fpl_galgame.runtime.time import iso_utc


def project_out(row: GalgameWorkshopProject) -> GalgameWorkshopProjectOut:
    return GalgameWorkshopProjectOut(
        id=row.id,
        title=row.title,
        is_official=row.is_official,
        status=row.status,  # type: ignore[arg-type]
        revision=row.revision,
        created_at=iso_utc(row.created_at),
        updated_at=iso_utc(row.updated_at),
    )
