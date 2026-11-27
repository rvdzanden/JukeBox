registerVisual({
  name: 'Dancing Bot',
  start: function(el, api){
    var c=document.createElement('canvas');
    c.style.cssText='position:absolute;inset:0;width:100%;height:100%';
    el.appendChild(c);
    var x=c.getContext('2d'), self=this, ph=0, last=0;
    this._run=true;
    function loop(ts){
      if(!self._run)return;
      requestAnimationFrame(loop);
      if(c.width!==el.clientWidth||c.height!==el.clientHeight){c.width=el.clientWidth;c.height=el.clientHeight;}
      var w=c.width,h=c.height,e=api.energy();
      var dt=Math.min(0.05,(ts-last)/1000)||0.016; last=ts;
      // op de tel: één beweging per tel (links/rechts om en om); oudere jukebox: vrij tempo
      var B=api.beat&&api.beat(); if(B){ph=(B.count+B.phase)*Math.PI;} else ph+=dt*(2.5+e*7);
      x.fillStyle='#05060c'; x.fillRect(0,0,w,h);
      // discovloer
      var tiles=10, tw=w/tiles, floorY=h*0.82;
      for(var i=0;i<tiles;i++){
        var hue=(i*36+ph*40)%360;
        x.fillStyle='hsla('+hue+',80%,'+(18+e*30)+'%,1)';
        x.beginPath();
        x.moveTo(i*tw,floorY); x.lineTo((i+1)*tw,floorY);
        x.lineTo((i+0.5)*tw+ (i-tiles/2)*18, h); x.lineTo((i-0.5)*tw+(i-tiles/2)*18, h);
        x.closePath(); x.fill();
      }
      // robot
      var s=Math.min(w,h)/340, bounce=-e*30*s;
      x.save(); x.translate(w/2, floorY+bounce);
      x.lineWidth=3*s;
      function box(bx,by,bw,bh,fill){x.fillStyle=fill;x.strokeStyle='#9fd8ff';x.fillRect(bx,by,bw,bh);x.strokeRect(bx,by,bw,bh);}
      // benen
      var lk=Math.sin(ph)*e*14*s;
      box(-26*s,-70*s+Math.abs(lk),20*s,70*s-Math.abs(lk),'#3a4a63');
      box(6*s,-70*s+Math.abs(-lk),20*s,70*s-Math.abs(-lk),'#3a4a63');
      // romp
      box(-34*s,-150*s,68*s,84*s,'#54678a');
      // borstlampje op de beat
      x.fillStyle='hsl('+(ph*60%360)+',95%,'+(35+e*45)+'%)';
      x.beginPath(); x.arc(0,-110*s,10*s+e*6*s,0,7); x.fill();
      // armen (pompen op de beat)
      function arm(side){
        x.save(); x.translate(side*34*s,-142*s);
        x.rotate(side*(-0.6-Math.max(0,Math.sin(ph+ (side>0?0:Math.PI)))* (0.9+e*1.3)));
        box(-8*s,0,16*s,44*s,'#54678a');
        x.translate(0,44*s);
        x.rotate(side*-0.5);
        box(-7*s,0,14*s,38*s,'#3a4a63');
        x.fillStyle='#9fd8ff'; x.beginPath(); x.arc(0,42*s,9*s,0,7); x.fill();
        x.restore();
      }
      arm(1); arm(-1);
      // hoofd
      x.save(); x.translate(0,-150*s); x.rotate(Math.sin(ph*1.1)*0.15);
      box(-24*s,-40*s,48*s,40*s,'#54678a');
      x.fillStyle='hsl('+(120+e*120)+',100%,60%)';
      x.fillRect(-15*s,-30*s,10*s,8*s); x.fillRect(5*s,-30*s,10*s,8*s);
      x.fillStyle='#0a0c14'; x.fillRect(-12*s,-12*s,24*s,4*s);
      x.strokeStyle='#9fd8ff'; x.beginPath(); x.moveTo(0,-40*s); x.lineTo(0,-52*s); x.stroke();
      x.fillStyle='#ff2d78'; x.beginPath(); x.arc(0,-54*s,4*s+e*4*s,0,7); x.fill();
      x.restore();
      x.restore();
    }
    requestAnimationFrame(loop);
  },
  stop: function(){ this._run=false; }
});
