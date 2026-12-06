import {buildApp} from './app.js';
const port=Number(process.env.PORT??'3000');
if(!Number.isInteger(port)||port<1||port>65535) throw new Error('invalid port');
const app=buildApp();
for(const signal of ['SIGINT','SIGTERM'] as const) process.once(signal,()=>{void app.close().catch(()=>{process.exitCode=1;});});
// Loopback by default. Deployment adapters must choose an exposed listener explicitly.
await app.listen({host:'127.0.0.1',port});
