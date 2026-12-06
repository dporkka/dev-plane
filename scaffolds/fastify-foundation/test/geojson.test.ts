import assert from 'node:assert/strict';
import {test} from 'node:test';
import {parsePointCollection,exportPointCollection} from '../src/geojson.js';
const feature={type:'Feature',geometry:{type:'Point',coordinates:[179,12]},properties:{label:'station'}};
const collection={type:'FeatureCollection',features:[feature]};
test('bounded point GeoJSON round trips and rejects invalid or unrecognized input',()=>{
 const points=parsePointCollection(collection);
 assert.deepEqual(points,[{longitude:179,latitude:12,label:'station'}]);
 assert.deepEqual(exportPointCollection(points),collection);
 for(const invalid of [
  {...collection,crs:{name:'other'}},
  {...collection,features:[{...feature,geometry:{type:'Point',coordinates:[181,12]}}]},
  {...collection,features:[{...feature,geometry:{type:'Point',coordinates:[179,12,0]}}]},
  {...collection,features:[{...feature,properties:{label:'station',tenantId:'other'}}]},
  {...collection,features:[{...feature,properties:{label:String.fromCharCode(0)}}]},
  {...collection,features:Array.from({length:501},()=>feature)},
 ])assert.throws(()=>parsePointCollection(invalid));
});
