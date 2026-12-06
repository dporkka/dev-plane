import {isBoundedText} from './resource.js';

export type PointInput=Readonly<{longitude:number;latitude:number;label:string}>;
export const maxPoints=500;
function object(input:unknown,keys:readonly string[]):Record<string,unknown>{
 if(typeof input!=='object'||input===null||Array.isArray(input)||![Object.prototype,null].includes(Object.getPrototypeOf(input))||
    Object.keys(input).length!==keys.length||keys.some(k=>!Object.hasOwn(input,k)))throw new Error('invalid GeoJSON object');
 return input as Record<string,unknown>;
}
export function validatePoint(input:unknown):PointInput{
 const o=object(input,['longitude','latitude','label']);
 const {longitude,latitude,label}=o;
 if(typeof longitude!=='number'||!Number.isFinite(longitude)||longitude < -180||longitude>180||
    typeof latitude!=='number'||!Number.isFinite(latitude)||latitude < -90||latitude>90||!isBoundedText(label))throw new Error('invalid WGS84 point');
 return {longitude,latitude,label};
}
/** This is deliberately a strict WGS84 two-dimensional Point subset, not
 * arbitrary GeoJSON. Bound the incoming document bytes before JSON parsing. */
export function parsePointCollection(input:unknown):readonly PointInput[]{
 const collection=object(input,['type','features']);
 if(collection.type!=='FeatureCollection'||!Array.isArray(collection.features)||collection.features.length>maxPoints)throw new Error('invalid or oversized point collection');
 return collection.features.map(feature=>{
  const f=object(feature,['type','geometry','properties']);
  if(f.type!=='Feature')throw new Error('invalid point feature');
  const g=object(f.geometry,['type','coordinates']),p=object(f.properties,['label']);
  if(g.type!=='Point'||!Array.isArray(g.coordinates)||g.coordinates.length!==2)throw new Error('expected two-dimensional point');
  return validatePoint({longitude:g.coordinates[0],latitude:g.coordinates[1],label:p.label});
 });
}
export function exportPointCollection(input:readonly PointInput[]){
 if(!Array.isArray(input)||input.length>maxPoints)throw new Error('oversized point collection');
 return {type:'FeatureCollection',features:input.map(value=>{
  const p=validatePoint(value);
  return {type:'Feature',geometry:{type:'Point',coordinates:[p.longitude,p.latitude]},properties:{label:p.label}};
 })};
}
