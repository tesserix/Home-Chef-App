export function canOpenReviewPath(path: string, applicant: boolean): boolean {
  return path === '/' || (applicant && (path === '/documents/renew' || path === '/application-profile'));
}
