/** Optional map-independent WGS84 viewport contract. Coordinates are in
 * longitude/latitude order; no tile service or geocoder is required. */
export type Viewport=Readonly<{west:number;south:number;east:number;north:number}>;
export function parseViewport(input:Viewport):readonly Viewport[]{
  const {west,south,east,north}=input;
  if (![west,south,east,north].every(Number.isFinite)||west < -180||west>180||east < -180||east>180||south < -90||north>90||south>=north||west===east|| (west===180&&east===-180)) throw new Error('invalid viewport');
  if (west<east) return [{west,south,east,north}];
  const boxes:Viewport[]=[];
  if (west<180) boxes.push({west,south,east:180,north});
  if (east>-180) boxes.push({west:-180,south,east,north});
  return boxes;
}
