interface SpeedPoint {
  time: number;
  speed: number;
}

function getNiceMaxScale(maxSpeed: number): number {
  const MB = 1024 * 1024;
  if (maxSpeed <= 1 * MB) return 1 * MB;
  if (maxSpeed <= 5 * MB) return 5 * MB;
  if (maxSpeed <= 10 * MB) return 10 * MB;
  if (maxSpeed <= 25 * MB) return 25 * MB;
  if (maxSpeed <= 50 * MB) return 50 * MB;
  if (maxSpeed <= 100 * MB) return 100 * MB;
  const inMB = Math.ceil(maxSpeed / MB / 25) * 25;
  return inMB * MB;
}

export class SpeedGraph {
  private canvas: HTMLCanvasElement | null = null;
  private ctx: CanvasRenderingContext2D | null = null;
  private points: SpeedPoint[] = [];
  private maxPoints = 22;
  private peakSpeed = 0;
  private resizeObserver: ResizeObserver | null = null;

  constructor(canvasId: string) {
    this.canvas = document.getElementById(canvasId) as HTMLCanvasElement | null;
    if (this.canvas) {
      this.ctx = this.canvas.getContext('2d');
      const now = Date.now();
      for (let i = this.maxPoints; i >= 0; i--) {
        this.points.push({ time: now - i * 2500, speed: 0 });
      }

      if (typeof ResizeObserver !== 'undefined' && this.canvas.parentElement) {
        this.resizeObserver = new ResizeObserver(() => {
          this.render();
        });
        this.resizeObserver.observe(this.canvas.parentElement);
      }

      this.render();
    }
  }

  public addSpeed(speed: number) {
    const clean = Math.max(0, speed);
    if (clean > this.peakSpeed) {
      this.peakSpeed = clean;
    }
    this.points.push({ time: Date.now(), speed: clean });
    if (this.points.length > this.maxPoints) {
      this.points.shift();
    }
    this.render();
  }

  public getPeakSpeed(): number {
    return this.peakSpeed;
  }

  public render() {
    if (!this.canvas || !this.ctx) return;
    const canvas = this.canvas;
    const ctx = this.ctx;

    const rect = canvas.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;
    const width = Math.max(180, rect.width || 212);
    const height = Math.max(76, rect.height || 88);

    if (canvas.width !== Math.round(width * dpr) || canvas.height !== Math.round(height * dpr)) {
      canvas.width = Math.round(width * dpr);
      canvas.height = Math.round(height * dpr);
    }

    ctx.save();
    ctx.scale(dpr, dpr);
    ctx.clearRect(0, 0, width, height);

    const padL = 6;
    const padR = 8;
    const padT = 10;
    const padB = 8;
    const plotW = width - padL - padR;
    const plotH = height - padT - padB;

    const currentMax = Math.max(...this.points.map((p) => p.speed), 0);
    const topScale = getNiceMaxScale(currentMax);

    // Subtle horizontal technical grid rules
    ctx.strokeStyle = '#1E1E24';
    ctx.lineWidth = 1;
    for (let i = 1; i <= 2; i++) {
      const y = Math.round(padT + (plotH / 3) * i) + 0.5;
      ctx.beginPath();
      ctx.moveTo(padL, y);
      ctx.lineTo(width - padR, y);
      ctx.stroke();
    }

    if (this.points.length < 2) {
      ctx.restore();
      return;
    }

    const getX = (idx: number) => padL + (plotW / (this.points.length - 1)) * idx;
    const getY = (val: number) => {
      if (val <= 0) return padT + plotH - 1;
      return padT + plotH - (Math.min(val, topScale) / topScale) * plotH;
    };

    // Smooth curve helper
    const traceCurve = () => {
      ctx.moveTo(getX(0), getY(this.points[0].speed));
      for (let i = 1; i < this.points.length; i++) {
        const prevX = getX(i - 1);
        const prevY = getY(this.points[i - 1].speed);
        const curX = getX(i);
        const curY = getY(this.points[i].speed);
        const midX = (prevX + curX) / 2;
        ctx.quadraticCurveTo(prevX, prevY, midX, (prevY + curY) / 2);
      }
      const last = this.points.length - 1;
      ctx.lineTo(getX(last), getY(this.points[last].speed));
    };

    // Subtle emerald gradient fill
    const grad = ctx.createLinearGradient(0, padT, 0, padT + plotH);
    grad.addColorStop(0, 'rgba(16, 185, 129, 0.24)');
    grad.addColorStop(1, 'rgba(16, 185, 129, 0.01)');

    ctx.beginPath();
    ctx.moveTo(getX(0), padT + plotH);
    ctx.lineTo(getX(0), getY(this.points[0].speed));
    for (let i = 1; i < this.points.length; i++) {
      const prevX = getX(i - 1);
      const prevY = getY(this.points[i - 1].speed);
      const curX = getX(i);
      const curY = getY(this.points[i].speed);
      const midX = (prevX + curX) / 2;
      ctx.quadraticCurveTo(prevX, prevY, midX, (prevY + curY) / 2);
    }
    const lastIdx = this.points.length - 1;
    ctx.lineTo(getX(lastIdx), getY(this.points[lastIdx].speed));
    ctx.lineTo(getX(lastIdx), padT + plotH);
    ctx.closePath();
    ctx.fillStyle = grad;
    ctx.fill();

    // Crisp emerald line stroke
    ctx.beginPath();
    traceCurve();
    ctx.strokeStyle = '#10B981';
    ctx.lineWidth = 1.75;
    ctx.lineJoin = 'round';
    ctx.stroke();

    // Current telemetry point indicator
    const lastX = getX(lastIdx);
    const lastY = getY(this.points[lastIdx].speed);

    ctx.beginPath();
    ctx.arc(lastX, lastY, 3, 0, Math.PI * 2);
    ctx.fillStyle = '#10B981';
    ctx.fill();

    ctx.restore();
  }

  public destroy() {
    this.resizeObserver?.disconnect();
  }
}
