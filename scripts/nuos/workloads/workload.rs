// SPDX-License-Identifier: MIT
use std::{env,process,thread,time::Instant};
const BATCH:usize=128;
const ROUNDS:usize=64;
fn work(worker:usize)->u64 {
 let mut sum=0u64;
 for r in 0..ROUNDS {
  let mut rows:Vec<(usize,Vec<u8>)>=Vec::with_capacity(BATCH);
  for i in 0..BATCH {
   let key=(i*13+r*7+worker)%64;
   let mut payload=vec![0u8;64+key*32];
   for (j,value) in payload.iter_mut().enumerate(){*value=((i+r+worker+j)%256) as u8;}
   rows.push((key,payload));
  }
  rows.sort_by_key(|row|row.0);
  for (key,payload) in rows {sum+=u64::from(payload[0])+key as u64;}
 }
 sum
}
fn main(){
 let args:Vec<_>=env::args().collect();
 if args.len()!=2{process::exit(2);}
 let n=match args[1].parse::<usize>(){Ok(n @ 1..=4)=>n,_=>process::exit(2)};
 let start=Instant::now();
 let workers:Vec<_>=(0..n).map(|i|thread::spawn(move||work(i))).collect();
 let sum:u64=workers.into_iter().map(|worker|worker.join().expect("worker failed")).sum();
 println!("records={} checksum={} elapsed_ns={}",n*BATCH*ROUNDS,sum,start.elapsed().as_nanos());
}
