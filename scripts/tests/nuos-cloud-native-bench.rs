// Standalone qualification fixture. Requires explicitly authorized Cloud libraries
// at an exact reviewed revision; not linked into Dev Plane or an OS distribution.
// Reports batch-average latency, not per-operation tail latency or a speedup.
use bump_allocator::BumpArena;
use spsc_ring_buffer::{MessageEnvelope, RingBuffer, RingHeader};
use std::hint::black_box;
use std::time::Instant;

fn report(label: &str, mut samples: Vec<f64>, operations: usize, elapsed: f64) {
    samples.sort_by(f64::total_cmp);
    println!("{label} operations={operations} elapsed_s={elapsed:.6} ops_per_s={:.0} batch_avg_p50_ns={:.2} batch_avg_p95_ns={:.2}",
        operations as f64/elapsed, samples[samples.len()/2], samples[(samples.len()*95).div_ceil(100)-1]);
}

fn alloc(threads: usize) {
    const TOTAL: usize = 262144;
    const RUNS: usize = 7;
    // Alignment and lifetime satisfy BumpArena::new. The backing storage is
    // accessed only by the arena while it lives. No concurrent reset or payload access.
    let mut storage = vec![0u64; 32*1024*1024/8];
    let arena = unsafe { BumpArena::new(storage.as_mut_ptr().cast(), (storage.len()*8) as u32) };
    let mut samples = Vec::new();
    let mut elapsed = 0.0;
    for _ in 0..RUNS {
        arena.reset();
        let start = Instant::now();
        std::thread::scope(|scope| {
            let mut handles = Vec::new();
            for _ in 0..threads {
                let a = &arena;
                handles.push(scope.spawn(move || {
                    for _ in 0..TOTAL/threads { black_box(a.alloc(64, 1).expect("allocation")); }
                }));
            }
            for handle in handles { handle.join().expect("worker"); }
        });
        let secs = start.elapsed().as_secs_f64();
        assert_eq!(arena.alloc_count() as usize, TOTAL);
        elapsed += secs;
        samples.push(secs*1e9/TOTAL as f64);
    }
    report(if threads==1 {"alloc-one-thread"} else {"alloc-two-thread-shared-arena"}, samples, TOTAL*RUNS, elapsed);
}

fn ring() {
    const BATCH: usize = 16384;
    const RUNS: usize = 64;
    let mut header = RingHeader::new(1024);
    let mut storage = vec![MessageEnvelope::default();1024];
    let mut ring = RingBuffer::new(&mut header, &mut storage).unwrap();
    let mut samples = Vec::new();
    let mut elapsed = 0.0;
    for _ in 0..RUNS {
        let start = Instant::now();
        for i in 0..BATCH {
            let id = black_box(i as u32);
            ring.push(MessageEnvelope::new(id,1,0,0)).unwrap();
            assert_eq!(black_box(ring.pop().unwrap()).recipient_id,id);
        }
        let secs = start.elapsed().as_secs_f64();
        assert!(ring.is_empty());
        elapsed += secs;
        samples.push(secs*1e9/BATCH as f64);
    }
    report("ring-same-thread-push-pop-pair", samples, BATCH*RUNS, elapsed);
}

fn main() {
    match std::env::args().nth(1).as_deref() {
        Some("alloc1") => alloc(1),
        Some("alloc2") => alloc(2),
        Some("ring") => ring(),
        _ => panic!("expected alloc1, alloc2 or ring"),
    }
}
