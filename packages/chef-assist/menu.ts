export type Review = { reason: string; acknowledged: boolean };
export type Suggestion = {
  name: string;
  description: string;
  jpeg: string | null;
  fix: 'brighten' | 'dim' | 'contrast' | 'none' | 'retake';
};
export type Comparison = {
  grams: number;
  detail?: string;
  low?: number;
  high?: number;
  pending?: boolean;
  online?: { source: string; inr: number }[] | null;
};
export const risk =
  'I understand this price may reduce orders and repeat purchases. I’ll review it if demand falls.';
export const advice = {
  brighten: 'The dish looks dark. Compare the brighter version.',
  dim: 'The lighting looks harsh. Compare the softer version.',
  contrast: 'The photo looks flat. Compare the added contrast.',
  retake: 'Try a clear photo in natural light with the whole dish visible and no personal details.',
  none: 'No lighting changes suggested.',
};
export function validReview(reason: string, acknowledged: boolean) {
  const length = Array.from(reason.trim()).length;
  return (
    acknowledged &&
    length >= 15 &&
    length <= 400 &&
    new Set(reason.toLowerCase().match(/\p{L}/gu)).size >= 4
  );
}
export function fillBlanks(
  name: string,
  description: string,
  draft: Pick<Suggestion, 'name' | 'description'>,
) {
  return {
    ...(!name.trim() && draft.name ? { name: draft.name } : {}),
    ...(!description.trim() && draft.description ? { description: draft.description } : {}),
  };
}
export function comparison(data: Comparison) {
  const peer = data.low
    ? 'Local Fe3dr listings for ' +
      data.grams +
      ' g cost ₹' +
      data.low +
      (data.high !== data.low ? '–₹' + data.high : '') +
      '.'
    : 'No matching local Fe3dr listing found.';
  const web = data.online?.map((x) => '₹' + x.inr + ' (' + x.source + ')').join(', ');
  return [
    peer,
    ...(data.detail
      ? ['Wikipedia describes this dish as “' + data.detail + '”. Your recipe may differ.']
      : []),
    web
      ? 'Search results show ' + web + '. Check current prices before relying on them.'
      : data.pending
        ? 'Online lookup queued. Check again in a minute.'
        : 'No online price available.',
    'You choose your price.',
  ].join(' ');
}
