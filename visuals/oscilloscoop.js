registerVisual({
  name: 'Oscilloscoop (klassiek)',
  start: function(el, api){
    var c=document.createElement('canvas');
    c.style.cssText='position:absolute;inset:0;width:100%;height:100%';
    el.appendChild(c);
    var x=c.getContext('2d'), self=this;
    this._run=true;
    function loop(ts){
      if(!self._run)return;
      requestAnimationFrame(loop);
      if(c.width!==el.clientWidth||c.height!==el.clientHeight){c.width=el.clientWidth;c.height=el.clientHeight;}
      var w=c.width,h=c.height,e=api.energy(),an=api.analyser();
      x.fillStyle='rgba(0,0,0,0.25)'; x.fillRect(0,0,w,h);
      var n=256, mid=h/2, amp=h*0.32;
      x.lineWidth=3;
      x.shadowBlur=18;
      x.shadowColor='hsl('+(ts/20%360)+',100%,55%)';
      x.strokeStyle='hsl('+(ts/20%360)+',100%,65%)';
      x.beginPath();
      if(an){
        var arr=new Uint8Array(an.fftSize);
        an.getByteTimeDomainData(arr);
        for(var i=0;i<n;i++){
          var v=(arr[Math.floor(i*arr.length/n)]-128)/128;
          var px=i/(n-1)*w, py=mid+v*amp*1.6;
          i?x.lineTo(px,py):x.moveTo(px,py);
        }
      } else {
        for(var i=0;i<n;i++){
          var t=i/(n-1);
          var v=Math.sin(t*12.5+ts/90)*0.5+Math.sin(t*33+ts/45)*0.3;
          var py=mid+v*amp*(0.25+e);
          var px=t*w;
          i?x.lineTo(px,py):x.moveTo(px,py);
        }
      }
      x.stroke();
      x.shadowBlur=0;
    }
    requestAnimationFrame(loop);
  },
  stop: function(){ this._run=false; }
});
