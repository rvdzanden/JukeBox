registerVisual({
  name: 'Dancing Stick Figures',
  start: function(el, api){
    var c=document.createElement('canvas');
    c.style.cssText='position:absolute;inset:0;width:100%;height:100%';
    el.appendChild(c);
    var x=c.getContext('2d'), self=this, last=0;
    this._run=true;
    var figs=[];
    for(var i=0;i<7;i++)figs.push({
      fx:(i+0.5)/7, off:Math.random()*6.28, style:i%3,
      hue:Math.floor(Math.random()*360), ph:0
    });
    function fig(f,e,gx,gy,s){
      var p=f.ph;
      x.strokeStyle='hsl('+f.hue+',95%,62%)';
      x.lineWidth=4;
      x.lineCap='round';
      var jump=(f.style===1)?Math.max(0,Math.sin(p))*e*40:0;
      var sway=(f.style===2)?Math.sin(p)*14*e:0;
      x.save(); x.translate(gx+sway, gy-jump);
      // hoofd
      x.beginPath(); x.arc(0,-86*s,12*s,0,7); x.stroke();
      // lijf
      x.beginPath(); x.moveTo(0,-74*s); x.lineTo(0,-30*s); x.stroke();
      // armen: zwaaien (style 0), omhoog pompen (1), maaien (2)
      var a1,a2;
      if(f.style===0){a1=Math.sin(p)*1.2*(0.4+e);a2=Math.sin(p+3.14)*1.2*(0.4+e);}
      else if(f.style===1){a1=-2.2-Math.sin(p)*0.7*e;a2=-2.2-Math.sin(p+1.5)*0.7*e;}
      else {a1=Math.sin(p*2)*1.6*(0.3+e);a2=Math.cos(p*2)*1.6*(0.3+e);}
      x.beginPath(); x.moveTo(0,-66*s); x.lineTo(Math.sin(a1)*30*s,-66*s+Math.cos(a1)*30*s); x.stroke();
      x.beginPath(); x.moveTo(0,-66*s); x.lineTo(Math.sin(a2)*-30*s,-66*s+Math.cos(a2)*30*s); x.stroke();
      // benen
      var lk=Math.sin(p)*(0.4+e*0.6);
      x.beginPath(); x.moveTo(0,-30*s); x.lineTo(Math.sin(lk)*20*s,0); x.stroke();
      x.beginPath(); x.moveTo(0,-30*s); x.lineTo(Math.sin(-lk)*20*s,0); x.stroke();
      x.restore();
    }
    function loop(ts){
      if(!self._run)return;
      requestAnimationFrame(loop);
      if(c.width!==el.clientWidth||c.height!==el.clientHeight){c.width=el.clientWidth;c.height=el.clientHeight;}
      var w=c.width,h=c.height,e=api.energy();
      var dt=Math.min(0.05,(ts-last)/1000)||0.016; last=ts;
      x.fillStyle='rgba(4,5,10,0.5)'; x.fillRect(0,0,w,h);
      // spots
      for(var i=0;i<3;i++){
        var hue=(i*120+ts/30)%360;
        var g=x.createRadialGradient(w*(0.25+i*0.25),0,0,w*(0.25+i*0.25),0,h*0.9);
        g.addColorStop(0,'hsla('+hue+',80%,50%,'+(0.06+e*0.1)+')');
        g.addColorStop(1,'transparent');
        x.fillStyle=g; x.fillRect(0,0,w,h);
      }
      var s=Math.min(w,h)/520;
      var B=api.beat&&api.beat();
      figs.forEach(function(f,k){
        if(B){f.ph=(B.count+B.phase)*Math.PI+(f.off||(f.off=k*0.6));}   // iedereen op de tel, licht verschoven
        else f.ph+=dt*(3+e*8);
        fig(f,e,f.fx*w,h*0.9,s*1.6);
      });
    }
    requestAnimationFrame(loop);
  },
  stop: function(){ this._run=false; }
});
