import { WasmSessionRunner } from '@millsmess/client/browser';

export type Rules = {step: (style:number, point:number) => number};
const size = 12;
const point = (e: PointerEvent, canvas: HTMLCanvasElement) => {
  const box = canvas.getBoundingClientRect();
  const scale = (n: number) => Math.round(Math.max(0, Math.min(1, n)) * 65535);
  return [scale((e.clientX-box.left)/box.width), scale((e.clientY-box.top)/box.height)];
};

export function whiteboard(canvas: HTMLCanvasElement, rules: Rules) {
  const ctx = canvas.getContext('2d')!;
  const color = document.querySelector<HTMLInputElement>('#color')!;
  const width = document.querySelector<HTMLInputElement>('#width')!;
  const palette = document.getElementById('palette')!;
  let epoch = 0, allowed = false;
  let previous: number[] | undefined, pointer = -1;
  const base = document.createElement('canvas');
  base.width = canvas.width;
  base.height = canvas.height;
  const confirmed = base.getContext('2d')!;
  confirmed.lineCap = 'round';
  ctx.lineCap = 'round';
  for (const [label, value] of Object.entries({Pine:'#163e37', Blue:'#365ed6', Red:'#e64836', Orange:'#ef9d22', Purple:'#8e4ed1'})) {
    const swatch = document.createElement('button');
    swatch.title = label;
    swatch.style.backgroundColor = value;
    swatch.onclick = () => { color.value = value; color.dispatchEvent(new Event('input')); };
    color.addEventListener('input', () => swatch.classList.toggle('chosen', value === color.value));
    palette.append(swatch);
  }
  color.dispatchEvent(new Event('input'));
  width.oninput = () => document.getElementById('size')!.textContent = width.value + ' px';


  function paint(context: CanvasRenderingContext2D, d: DataView) {
    context.strokeStyle = 'rgb(' + [0,1,2].map(n => d.getUint8(n)).join(',') + ')';
    context.lineWidth = d.getUint8(3);
    context.beginPath();
    context.moveTo(d.getUint16(4),d.getUint16(6));
    context.lineTo(d.getUint16(8),d.getUint16(10));
    context.stroke();
  }

  const state = WasmSessionRunner.collection(size, (input, record) => {
    const style = input.getUint32(0);
    const from = rules.step(style,input.getUint32(4));
    if (from === -1) return false;
    record.setUint32(0,style);
    record.setUint32(4,from);
    record.setUint32(8,rules.step(style,input.getUint32(8)));
    return true;
  }, (changes, predicted, reset) => {
    if (reset) confirmed.clearRect(0,0,base.width,base.height);
    for (const stroke of changes) paint(confirmed,stroke);
    ctx.clearRect(0,0,canvas.width,canvas.height);
    ctx.drawImage(base,0,0);
    for (const stroke of predicted) paint(ctx,stroke);
  });

  function draw(e: PointerEvent) {
    if (!allowed || pointer !== e.pointerId) return;
    const current = point(e,canvas);
    const segment = new Uint8Array(size);
    const data = new DataView(segment.buffer);
    data.setUint32(0, parseInt(color.value.slice(1),16)*256 + Number(width.value));
    [...(previous ?? current), ...current].forEach((n,i) => data.setUint16(4+i*2,n));
    if (state.predict(segment)) previous = current;
  }
  canvas.onpointerdown = e => {
    if (!allowed || pointer !== -1) return;
    pointer = e.pointerId;
    canvas.setPointerCapture(pointer);
    draw(e);
  };
  canvas.onpointermove = draw;
  canvas.onlostpointercapture = e => {
    if (pointer === e.pointerId) { previous = undefined; pointer = -1; }
  };

  return {
    state,
    update(board: number, draw: boolean) {
      if (epoch !== board || allowed !== draw) {
        previous = undefined;
        pointer = -1;
      }
      if (epoch !== board || (allowed && !draw)) state.reset(board);
      epoch = board;
      allowed = draw;
      canvas.classList.toggle('enabled',draw);
      document.getElementById('tools')!.hidden = !draw;
      document.getElementById('readonly')!.hidden = draw;
    },
  };
}
