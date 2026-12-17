### Changed

- **A listing-cache fill no longer keeps two copies of every resolution
  candidate.** A saved entry shares the listed program's candidates, as it
  already shares its listing. A fill of a large repository went from 517 s
  and 15.2 GB to 355 s and 13.5 GB.
