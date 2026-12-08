// Fictional HTML5 gateway page of the demo (psm-gateway.html): the same drawn
// remote desktop as the embedded RDP scenes, at the size of the frame.
import { drawDesktop } from './rdp';

const canvas = document.getElementById('screen') as HTMLCanvasElement;
const draw = () => {
  const s = window.devicePixelRatio || 1;
  canvas.width = Math.floor(innerWidth * s);
  canvas.height = Math.floor(innerHeight * s);
  drawDesktop(canvas.getContext('2d')!, canvas.width, canvas.height, s);
};
draw();
addEventListener('resize', draw);
