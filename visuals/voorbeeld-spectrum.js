registerVisual({
  name: 'Spectrum bars',
  start: function(el, api){
    var c = document.createElement('canvas');
    c.style.cssText = 'position:absolute;inset:0;width:100%;height:100%';
    el.appendChild(c);
    var ctx = c.getContext('2d');
    var self = this; this._run = true;
    function loop(){
      if(!self._run) return;
      requestAnimationFrame(loop);
      if(c.width !== el.clientWidth || c.height !== el.clientHeight){
        c.width = el.clientWidth; c.height = el.clientHeight;
      }
      var n = 48, vals = [], an = api.analyser();
      if(an){
        var arr = new Uint8Array(an.frequencyBinCount);
        an.getByteFrequencyData(arr);
        for(var i=0;i<n;i++) vals.push(arr[Math.floor(i*arr.length/(n*1.5))]/255);
      } else {
        var e = api.energy();
        for(var i=0;i<n;i++) vals.push(Math.max(0, e*(0.45+0.55*Math.sin(Date.now()/300+i*0.55))));
      }
      ctx.clearRect(0,0,c.width,c.height);
      var bw = c.width/n;
      for(var i=0;i<n;i++){
        var h = vals[i]*c.height*0.8;
        var hue = (i*300/n + Date.now()/40) % 360;
        ctx.fillStyle = 'hsl('+hue+',90%,55%)';
        ctx.fillRect(i*bw+2, c.height-h, bw-4, h);
        ctx.fillStyle = 'rgba(255,255,255,0.85)';
        ctx.fillRect(i*bw+2, c.height-h-4, bw-4, 3);
      }
    }
    loop();
  },
  stop: function(){ this._run = false; }
});
